package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"desk/internal/domain"
	"desk/internal/reading"
)

//go:embed skills/pdf-ink.md
var inkSkill string

var (
	ErrInkUnconfigured = errors.New("未配置模型。可用「本地试笔」查看笔迹效果。")
	ErrInkFailed       = errors.New("模型返回的旁批格式不正确，未添加笔迹。")
	ErrInkNoMatch      = errors.New("模型选的文字无法在指定行唯一定位，未添加笔迹。")
	ErrInkNoTool       = errors.New("模型没有返回有效的圈画工具调用，未添加笔迹。")
	ErrInkRequest      = errors.New("未能取得模型回复，未添加笔迹。请检查模型连接。")
)

// InkIssue contains only local validation facts. Neither tool arguments nor
// textbook text may be copied into a progress event or an error response.
type InkIssue struct {
	cause  error
	reason string
}

func (e *InkIssue) Error() string { return e.reason }
func (e *InkIssue) Unwrap() error { return e.cause }
func issue(cause error, format string, args ...any) error {
	return &InkIssue{cause, fmt.Sprintf(format, args...)}
}

// A line ID can point to an exact, locally verified span without asking the
// model to transcribe typography. Never substitute this for a supplied quote.
func sourceQuote(line reading.InkLine) string {
	quote := strings.TrimSpace(line.Text)
	if utf8.RuneCountInString(quote) > 60 {
		runes := []rune(quote)[:60]
		for n := len(runes) - 1; n >= 17; n-- {
			if strings.ContainsRune("，。；、！？：,;:!? ", runes[n]) {
				runes = runes[:n+1]
				break
			}
		}
		quote = strings.TrimSpace(string(runes))
	}
	if _, ok := line.Locate(quote); !ok {
		return ""
	}
	return quote
}

type inkAction struct {
	LineID      int    `json:"line_id"`
	Quote       string `json:"quote"`
	Kind        string `json:"kind"`
	Color       string `json:"color"`
	Note        string `json:"note"`
	Explanation string `json:"explanation"`
}

// Keep teaching text tied to the verified quote during sorting. It belongs
// to the conversation, not the student's persistent SVG layer.
type plannedMark struct {
	reading.InkMark
	explanation string
}

type InkRequest struct {
	Instruction string  `json:"instruction"`
	Selection   *string `json:"selection,omitempty"`
	Preview     bool    `json:"preview"`
	Breakdown   bool    `json:"breakdown"`
}

// MarkPage is an isolated skill: no conversation, tools or other books are
// included. The model picks text; only the verified document supplies geometry.
func (r *Runtime) MarkPage(ctx context.Context, doc *reading.Document, page int, req InkRequest) (reading.InkBatch, error) {
	batch := reading.InkBatch{Page: page}
	instruction := strings.TrimSpace(req.Instruction)
	if req.Breakdown && (req.Preview || instruction != "") {
		return batch, domain.InvalidInput("段落拆解不能同时试笔或提交旁批指令")
	}
	if !req.Breakdown && !req.Preview && (instruction == "" || utf8.RuneCountInString(instruction) > 600) {
		return batch, domain.InvalidInput("请填写 1–600 字旁批指令")
	}
	if !req.Preview && r.provider == nil {
		return batch, ErrInkUnconfigured
	}
	lines, err := doc.InkLines(ctx, page)
	if err != nil {
		return batch, err
	}
	if len(lines) == 0 {
		return batch, domain.InvalidInput("本页没有可定位的文字，扫描页暂不支持旁批")
	}
	scope := lines
	if req.Selection != nil {
		scope, err = reading.SelectInkLines(lines, *req.Selection)
		if err != nil {
			return batch, err
		}
	}
	switch {
	case req.Breakdown:
		batch.Marks, err = r.breakdown(ctx, scope)
	case req.Preview:
		batch.Marks = previewInk(scope)
	default:
		batch.Marks, err = r.planInk(ctx, scope, instruction)
	}
	if err != nil {
		return batch, err
	}
	if !req.Breakdown {
		for i := range batch.Marks {
			batch.Marks[i].PlaceLeader(lines)
		}
	}
	if !req.Preview && len(batch.Marks) > 0 {
		err = doc.SaveInk(ctx, &batch)
	}
	return batch, err
}

func (r *Runtime) planInk(ctx context.Context, lines []reading.InkLine, instruction string) ([]reading.InkMark, error) {
	evidence := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		evidence = append(evidence, map[string]any{"id": line.ID, "text": line.Text})
	}
	body, err := json.Marshal(map[string]any{"instruction": instruction, "lines": evidence})
	if err != nil {
		return nil, err
	}
	prompt := inkSkill + "\n本次只批当前页或选段，选 0–6 处。只返回 JSON，不要输出正文或 Markdown。"
	reply, err := r.provider.Complete(ctx, []modelMessage{{Role: "system", Content: prompt}, {Role: "user", Content: string(body)}}, completionOptions{})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInkRequest, err)
	}
	return resolveInk(lines, reply.Content)
}

func resolveInk(lines []reading.InkLine, output string) ([]reading.InkMark, error) {
	plan, err := resolveInkPlan(lines, []string{output}, 6, false)
	if err != nil {
		return nil, err
	}
	marks := make([]reading.InkMark, len(plan))
	for i, item := range plan {
		marks[i] = item.InkMark
	}
	return marks, nil
}

func parseInkActions(output string) ([]inkAction, error) {
	var plan struct {
		Marks []inkAction `json:"marks"`
	}
	output = strings.TrimSpace(output)
	if strings.HasPrefix(output, "```json") && strings.HasSuffix(output, "```") {
		output = output[7 : len(output)-3]
	}
	dec := json.NewDecoder(strings.NewReader(output))
	dec.DisallowUnknownFields()
	if dec.Decode(&plan) != nil || dec.Decode(new(any)) != io.EOF || plan.Marks == nil {
		return nil, ErrInkFailed
	}
	return plan.Marks, nil
}

// Providers may split one requested plan into parallel calls. Validate them
// together, with the same total limit, before writing any of the pages.
func resolveInkPlan(lines []reading.InkLine, outputs []string, limit int, contents bool) ([]plannedMark, error) {
	actions, err := parseInkPlan(outputs, limit)
	if err != nil {
		return nil, err
	}
	return resolveInkActions(lines, actions, contents)
}

func parseInkPlan(outputs []string, limit int) ([]inkAction, error) {
	var actions []inkAction
	for _, output := range outputs {
		items, err := parseInkActions(output)
		if err != nil {
			return nil, issue(ErrInkFailed, "圈画参数格式不符，请只提交 marks 和工具指定的字段。")
		}
		if len(actions)+len(items) > limit {
			return nil, issue(ErrInkFailed, "本次最多标记 %d 处，收到 %d 处。", limit, len(actions)+len(items))
		}
		actions = append(actions, items...)
	}
	return actions, nil
}

func resolveInkActions(lines []reading.InkLine, actions []inkAction, contents bool) ([]plannedMark, error) {
	type target struct {
		page int
		rect [4]float64
	}
	seen := make(map[target]bool)
	marks := []plannedMark{}
	for i, a := range actions {
		if a.LineID < 1 || a.LineID > len(lines) {
			return nil, issue(ErrInkFailed, "第 %d 处批注没有对应的原文。请删除该项或重新选择 1–%d 内的行号，不必凑满数量。", i+1, len(lines))
		}
		line := lines[a.LineID-1]
		if a.Quote == "" {
			a.Quote = line.Target
			if contents {
				a.Quote = sourceQuote(line)
			}
		}
		if a.Kind == "" {
			a.Kind = "circle"
		}
		if a.Color == "" {
			a.Color = "red"
		}
		a.Quote, a.Note = strings.TrimSpace(a.Quote), strings.TrimSpace(a.Note)
		a.Explanation = strings.TrimSpace(a.Explanation)
		switch {
		case utf8.RuneCountInString(a.Quote) > 60:
			return nil, issue(ErrInkFailed, "第 %d 处引用超过 60 字。", i+1)
		case utf8.RuneCountInString(a.Note) > 32:
			return nil, issue(ErrInkFailed, "第 %d 处页边短注超过 32 字。", i+1)
		case utf8.RuneCountInString(a.Explanation) > 400:
			return nil, issue(ErrInkFailed, "第 %d 处讲解超过 400 字。", i+1)
		}
		switch a.Kind {
		case "circle", "underline", "wave", "highlight":
		default:
			return nil, issue(ErrInkFailed, "第 %d 处笔迹样式不支持。", i+1)
		}
		switch a.Color {
		case "red", "blue", "violet", "black", "gold":
		default:
			return nil, issue(ErrInkFailed, "第 %d 处颜色不支持。", i+1)
		}
		rect, ok := line.Locate(a.Quote)
		key := target{line.Page, rect}
		if !ok || line.ID != a.LineID {
			return nil, issue(errors.Join(ErrInkFailed, ErrInkNoMatch), "第 %d 处引用无法在第 %d 行唯一定位。", i+1, a.LineID)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		mark := reading.InkMark{Page: line.Page, Chapter: line.Chapter, LineEnd: line.LineEnd,
			Kind: a.Kind, Color: a.Color, Rect: rect, Quote: a.Quote, Note: a.Note}
		marks = append(marks, plannedMark{mark, a.Explanation})
	}
	return marks, nil
}

// A deliberately non-semantic, ephemeral pen sample. Never saved as AI work.
func previewInk(lines []reading.InkLine) []reading.InkMark {
	marks := []reading.InkMark{}
	samples := []reading.InkMark{{Kind: "circle", Color: "red", Note: "圈出关键词"},
		{Kind: "underline", Color: "violet"}, {Kind: "highlight", Color: "gold", Note: "试着用自己的话讲一遍"}}
	for _, line := range lines {
		m := samples[len(marks)]
		words := []rune(strings.TrimSpace(line.Text))
		if len(words) < 3 && len(lines) > 1 {
			continue
		}
		m.Quote = strings.TrimSpace(string(words[:min(len(words), 6+len(marks)*6)]))
		rect, ok := line.Locate(m.Quote)
		if !ok || (len(marks) > 0 && rect[1] < marks[len(marks)-1].Rect[3]+0.02) {
			continue
		}
		m.Rect = rect
		marks = append(marks, m)
		if len(marks) == len(samples) {
			break
		}
	}
	return marks
}
