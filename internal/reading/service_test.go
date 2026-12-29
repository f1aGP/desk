package reading

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/domain"
)

func TestDocumentPassage(t *testing.T) {
	ctx, dir, store := t.Context(), t.TempDir(), newTestStore(t)
	service := NewService(store, dir)
	m, err := store.SavePDF(ctx, dir, "os", "book.pdf", strings.NewReader("%PDF-1.7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Document(ctx, "network", m.ID); !errors.Is(err, domain.ErrMissing) {
		t.Fatalf("wrong subject: %v", err)
	}
	blocks := filepath.Join(dir, m.storageKey+".parsed", "blocks")
	if err := os.MkdirAll(blocks, 0700); err != nil {
		t.Fatal(err)
	}
	const page = `[{"id":3,"text":"anchor","rect":[0,0,0.4,0.1]}, {"id":4,"text":"other column","rect":[0.6,0,1,0.1]}]`
	if err := os.WriteFile(filepath.Join(blocks, "2.json"), []byte(page), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := service.Document(ctx, "os", m.ID)
	if err != nil {
		t.Fatal(err)
	}
	passage, err := doc.Nearby(2, 3)
	if err != nil || passage.MaterialID != m.ID || passage.Page != 2 || passage.AnchorID != 3 ||
		len(passage.Blocks) != 1 || passage.Blocks[0].Text != "anchor" {
		t.Fatalf("passage = %+v, err = %v", passage, err)
	}
}
