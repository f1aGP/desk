package agent

import (
	"strings"
	"testing"

	"desk/internal/memory"
)

func TestMemoryProposalRequiresConfirmation(t *testing.T) {
	var call ToolCall
	call.Function.Name = "propose_memory"
	call.Function.Arguments = `{"text":"用咖啡店举例","scope":"subject","status":"active"}`
	entry, ok := toolEntry(call)
	if !ok || entry.Status != "pending" || entry.Kind != "memory" {
		t.Fatalf("unexpected tool proposal: %+v", entry)
	}
	state := memory.State{Entries: []memory.Entry{entry}}
	if strings.Contains(prompt("操作系统", "2026-12-01", state), entry.Text) {
		t.Fatal("pending memory was included in the prompt")
	}
	state.Entries[0].Status = "active"
	if !strings.Contains(prompt("操作系统", "2026-12-01", state), entry.Text) {
		t.Fatal("confirmed memory missing from prompt")
	}
}
