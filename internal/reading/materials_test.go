package reading

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/domain"
)

func TestSavePDF(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t)

	const pdf = "%PDF-1.7\n%%EOF\n"
	ctx := t.Context()
	files := filepath.Join(dir, "materials")
	material, err := store.SavePDF(ctx, files, "os", "../教材.pdf", strings.NewReader(pdf))
	if err != nil {
		t.Fatal(err)
	}
	var subject, filename, key string
	var size int64
	if err := store.db.QueryRowContext(ctx, `SELECT subject_id, filename, storage_key, size_bytes FROM materials WHERE id=?`, material.ID).
		Scan(&subject, &filename, &key, &size); err != nil {
		t.Fatal(err)
	}
	if subject != "os" || filename != "教材.pdf" || size != int64(len(pdf)) || !strings.HasPrefix(key, "material-") || filepath.Base(key) != key {
		t.Fatalf("unexpected metadata: subject=%q filename=%q key=%q size=%d", subject, filename, key, size)
	}
	content, err := os.ReadFile(filepath.Join(files, key))
	if err != nil || string(content) != pdf {
		t.Fatalf("stored bytes = %q, err = %v", content, err)
	}
}

func TestSavePDFKeepsNoFileOrRowOnFailure(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t)
	files := filepath.Join(dir, "materials")
	ctx := t.Context()
	for _, tc := range []struct {
		name, subject, body string
		want                error
	}{
		{"unknown subject", "unknown", "%PDF-1.7", domain.ErrMissing},
		{"not PDF", "os", "ordinary text", ErrInvalidPDF},
		{"too large", "os", "%PDF-" + strings.Repeat("x", MaxPDFBytes), ErrPDFTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.SavePDF(ctx, files, tc.subject, "book.pdf", strings.NewReader(tc.body)); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_material BEFORE INSERT ON materials
		BEGIN SELECT RAISE(ABORT, 'test failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SavePDF(ctx, files, "os", "book.pdf", strings.NewReader("%PDF-1.7")); err == nil {
		t.Fatal("expected SQLite insertion failure")
	}
	entries, err := os.ReadDir(files)
	if err != nil || len(entries) != 0 {
		t.Fatalf("files after failed saves = %v, %v", entries, err)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM materials`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rows after failed saves = %d, %v", count, err)
	}
}
