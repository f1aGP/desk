package agent

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Declare the deliverable on the first read, before seeing the book. This is
// not permission to persist ink. Later tool results cannot change the task.
type pdfTask string

const (
	answerTask pdfTask = "answer"
	markTask   pdfTask = "annotate"
	teachTask  pdfTask = "annotate_and_explain"
)

func (s *pdfSession) wantsInk() bool {
	return s.task == markTask || s.task == teachTask
}

func (s *pdfSession) mayDraw() bool {
	return !s.access.readOnly && len(s.lines) > 0 && (s.access.selected || s.wantsInk())
}

// Compile both schemas once. The initial read also chooses the deliverable,
// without a separate classification request or an extra tool call.
type readSpec struct{ initial, followup json.RawMessage }

func readTool(name, description, parameters string) *readSpec {
	var schema struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties bool                       `json:"additionalProperties"`
	}
	if err := json.Unmarshal([]byte(parameters), &schema); err != nil {
		panic(err)
	}
	schema.Properties["task"] = json.RawMessage(`{"type":"string","enum":["answer","annotate","annotate_and_explain"],"description":"本轮学生想要的结果：回答或建议、在原文留笔迹、留笔迹并讲解。"}`)
	schema.Required = append(schema.Required, "task")
	initial, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return &readSpec{pdfTool(name, description, string(initial)), pdfTool(name, description, parameters)}
}

// Only local diagnostics can trigger read repair. Access failures, forged
// heading IDs, unavailable tools and unexpected read fields are terminal.
type argumentIssue string

func (e argumentIssue) Error() string { return string(e) }
func (e argumentIssue) Unwrap() error { return ErrInvalidTool }

func (s *pdfSession) readTask(input map[string]json.RawMessage) (pdfTask, error) {
	raw, ok := input["task"]
	if !ok {
		if s.task != "" {
			return s.task, nil
		}
		if s.access.readOnly {
			return answerTask, nil
		}
		return "", argumentIssue("首次取材请声明 task：answer、annotate 或 annotate_and_explain。")
	}
	delete(input, "task")
	var task pdfTask
	if json.Unmarshal(raw, &task) != nil || task != answerTask && task != markTask && task != teachTask {
		return "", argumentIssue("task 只能是 answer、annotate 或 annotate_and_explain。")
	}
	if s.access.readOnly && task != answerTask || s.task != "" && task != s.task {
		return "", ErrInvalidTool
	}
	if s.access.writable && task == answerTask {
		return "", argumentIssue("本轮是 /旁批 指令，请按是否需要讲解选择 annotate 或 annotate_and_explain。")
	}
	return task, nil
}

func (s *pdfSession) repairArguments(calls []ToolCall, err error, last bool) ([]string, error) {
	var arg argumentIssue
	var ink *InkIssue
	if !errors.As(err, &arg) && !errors.As(err, &ink) {
		return nil, err
	}
	if last || s.repaired {
		if arg != "" {
			return nil, issue(ErrInvalidTool, "伴学没能完成查书：%s", arg)
		}
		return nil, err
	}
	s.repaired = true
	msg := "本组请求未执行，请按工具定义重新提交。" + err.Error()
	if ink != nil {
		s.record("重新核对批注与原文")
		msg += fmt.Sprintf(" 再次调用 annotate_pdf，只提交能在原文中核对的标记，不必凑满 %d 处。line_id 必须用本轮 1–%d 内的原文 id，附非空 explanation，省略 quote。", s.markLimit(), len(s.lines))
	} else {
		s.record("重新核对取材参数")
	}
	data, _ := json.Marshal(map[string]any{"saved": false, "message": msg})
	feedback := make([]string, len(calls))
	for i := range feedback {
		feedback[i] = string(data)
	}
	return feedback, nil
}
