package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestReadingPositionsOnExistingCatalog(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "study.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Simulate a catalog created before reading positions were introduced.
	if _, err := db.Exec(`DROP TABLE reading_positions;
		INSERT INTO materials(id, subject_id, filename, storage_key, media_type, size_bytes, created_at)
		VALUES (17, 'os', 'book.pdf', 'm17.pdf', 'application/pdf', 100, '2026-12-01')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO reading_positions(material_id, locator, updated_at) VALUES (17, 38, '2026-12-02')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	var page int
	if err := db.QueryRow(`SELECT locator FROM reading_positions WHERE material_id=17`).Scan(&page); err != nil || page != 38 {
		t.Fatalf("saved position after migration: page=%d err=%v", page, err)
	}
}

func TestUnmappedChapterRollsBackMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE reading_progress (subject_id TEXT PRIMARY KEY, chapter_number INTEGER, last_opened_at TEXT);
		INSERT INTO reading_progress VALUES ('os', 999, '2026-12-01')`)
	if err != nil {
		t.Fatal(err)
	}
	if migrated, err := Open(path); err == nil {
		migrated.Close()
		t.Fatal("migration accepted a chapter that cannot be mapped")
	}
	var chapter int
	if err := db.QueryRow(`SELECT chapter_number FROM reading_progress WHERE subject_id='os'`).Scan(&chapter); err != nil || chapter != 999 {
		t.Fatalf("original progress lost: chapter=%d err=%v", chapter, err)
	}
}
