package memory

import (
	"path/filepath"
	"testing"

	"desk/internal/database"
)

func TestSaveTurnRollsBackMessagesOnEntryFailure(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "study.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_entry BEFORE INSERT ON entries
		BEGIN SELECT RAISE(ABORT, 'test failure'); END;`); err != nil {
		t.Fatal(err)
	}
	store := NewStore(db)
	pending := []Entry{{Kind: "memory", Text: "多举例", Scope: "subject", Status: "pending"}}
	if err := store.SaveTurn(t.Context(), "os", "问题", "回答", pending); err == nil {
		t.Fatal("expected entry insert to fail")
	}
	state, err := store.State(t.Context(), "os", 10)
	if err != nil || len(state.Messages) != 0 || len(state.Entries) != 0 {
		t.Fatalf("partial turn: %+v, err = %v", state, err)
	}
}
