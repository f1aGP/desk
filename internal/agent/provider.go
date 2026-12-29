package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Provider struct {
	endpoint, key, name string
	client              *http.Client
	deepSeek            bool
	strictEndpoint      string
}

// StrictPDF is limited to the official DeepSeek endpoint. Custom providers
// use the same graph with the ordinary tool protocol, never a redirected key.
func (p *Provider) StrictPDF() bool { return p != nil && p.strictEndpoint != "" }

// ProviderStatusError exposes only a status code, never the provider's response body.
type ProviderStatusError int

func (e ProviderStatusError) Error() string { return fmt.Sprintf("model HTTP status %d", int(e)) }

func NewProvider(base, key, name string) (*Provider, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || name == "" {
		return nil, fmt.Errorf("set a valid LLM_BASE_URL and LLM_MODEL")
	}
	client := &http.Client{Timeout: 65 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base = strings.TrimRight(base, "/")
	var strictEndpoint string
	if (base == "https://api.deepseek.com" || base == "https://api.deepseek.com/beta") && os.Getenv("DESK_PDF_STRICT") != "0" {
		strictEndpoint = "https://api.deepseek.com/beta/chat/completions"
	}
	return &Provider{
		endpoint:       base + "/chat/completions",
		strictEndpoint: strictEndpoint,
		key:            key,
		name:           name,
		client:         client,
		deepSeek:       strings.EqualFold(u.Hostname(), "api.deepseek.com"),
	}, nil
}

var toolSpecs = []json.RawMessage{json.RawMessage(`
  {"type":"function","function":{"name":"propose_plan","description":"提出预约，等学生确认才成为学习计划","parameters":{"type":"object","properties":{"text":{"type":"string"},"date":{"type":"string","description":"本地日历日期 YYYY-MM-DD"}},"required":["text","date"]}}}`), json.RawMessage(`
  {"type":"function","function":{"name":"propose_memory","description":"建议保留一条长期偏好或稳定事实，确认前不纳入记忆","parameters":{"type":"object","properties":{"text":{"type":"string"},"scope":{"type":"string","enum":["shared","subject"]}},"required":["text","scope"]}}}`)}

var (
	ErrModelFiltered  = errors.New("模型服务未允许生成这次回复，未执行操作。")
	ErrModelTruncated = errors.New("模型回复达到长度上限，未执行操作。请缩小范围。")
)

type completionOptions struct {
	tools               []json.RawMessage
	maxTokens           int
	strict, requireTool bool
}

func (p *Provider) Complete(ctx context.Context, messages []modelMessage, opts completionOptions) (modelMessage, error) {
	var result modelMessage
	payload := map[string]any{"model": p.name, "messages": messages, "stream": false}
	if p.deepSeek {
		// Desk's tool loop does not store or replay reasoning_content.
		payload["thinking"] = map[string]string{"type": "disabled"}
	}
	if opts.maxTokens > 0 {
		payload["max_tokens"] = opts.maxTokens
	}
	endpoint := p.endpoint
	if len(opts.tools) > 0 {
		payload["tools"] = opts.tools
		payload["tool_choice"] = "auto"
		if opts.strict {
			if p.strictEndpoint == "" {
				return result, ErrInvalidTool
			}
			endpoint = p.strictEndpoint
			tools, err := strictPDFTools(opts.tools)
			if err != nil {
				return result, err
			}
			payload["tools"] = tools
			if opts.requireTool {
				payload["tool_choice"] = "required"
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		req.Header.Set("Authorization", "Bearer "+p.key)
	}
	res, err := p.client.Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return result, ProviderStatusError(res.StatusCode)
	}
	var response struct {
		Choices []struct {
			Message      modelMessage
			FinishReason string `json:"finish_reason"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&response); err != nil {
		return result, err
	}
	if len(response.Choices) == 0 {
		return result, fmt.Errorf("model returned no choice")
	}
	choice := response.Choices[0]
	switch choice.FinishReason {
	case "content_filter":
		return result, ErrModelFiltered
	case "length":
		if len(opts.tools) > 0 {
			return result, ErrModelTruncated
		}
	}
	return choice.Message, nil
}
