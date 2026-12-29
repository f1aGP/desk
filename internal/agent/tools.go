package agent

import (
	"encoding/json"
	"strings"

	"desk/internal/memory"
)

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func toolEntry(call ToolCall) (memory.Entry, bool) {
	var e memory.Entry
	if err := json.Unmarshal([]byte(call.Function.Arguments), &e); err != nil {
		return e, false
	}
	switch call.Function.Name {
	case "propose_plan":
		e.Kind, e.Scope = "plan", "subject"
	case "propose_memory":
		e.Kind, e.Date = "memory", ""
	default:
		return e, false
	}
	e.Status = "pending"
	e.Text = strings.TrimSpace(e.Text)
	return e, e.Valid()
}
