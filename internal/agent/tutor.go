package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
)

type Tutor struct {
	provider model
}

func NewTutor(provider model) *Tutor {
	return &Tutor{provider: provider}
}

func (t *Tutor) Ask(ctx context.Context, question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", domain.InvalidInput("请输入问题")
	}
	if utf8.RuneCountInString(question) > 1000 {
		return "", domain.InvalidInput("请把问题控制在 1000 字以内")
	}
	return t.ask(ctx, question, completionOptions{})
}

// CheckConnection exercises real generation without accepting a prompt or saving a turn.
func (t *Tutor) CheckConnection(ctx context.Context) error {
	_, err := t.ask(ctx, "请只回复：连接成功", completionOptions{maxTokens: 16})
	return err
}

func (t *Tutor) ask(ctx context.Context, question string, opts completionOptions) (string, error) {
	if t.provider == nil {
		return "", errors.New("学习辅导模型未配置")
	}

	messages := []modelMessage{
		{Role: "system", Content: "你是 Desk 的学习助手，用中文解释学生没懂的地方。"},
		{Role: "user", Content: question},
	}
	reply, err := t.provider.Complete(ctx, messages, opts)
	if err != nil {
		return "", fmt.Errorf("调用模型失败: %w", err)
	}
	answer := strings.TrimSpace(reply.Content)
	if answer == "" {
		return "", errors.New("模型返回了空答复")
	}
	return answer, nil
}
