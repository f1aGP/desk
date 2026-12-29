package database

import (
	"database/sql"
	"fmt"

	"desk/catalog"
)

func migrate(db *sql.DB) error {
	// New databases start with the legacy progress shape and follow the same
	// migration path as installations created before the catalog was added.
	_, err := db.Exec(`PRAGMA journal_mode=WAL;
		CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY, subject TEXT NOT NULL, role TEXT NOT NULL, body TEXT NOT NULL, at TEXT NOT NULL);
		CREATE INDEX IF NOT EXISTS messages_subject ON messages(subject,id);
		CREATE TABLE IF NOT EXISTS message_details (
			message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
			data BLOB NOT NULL
		);
		CREATE TABLE IF NOT EXISTS entries(id INTEGER PRIMARY KEY, subject TEXT NOT NULL, kind TEXT NOT NULL, body TEXT NOT NULL, due TEXT NOT NULL, status TEXT NOT NULL);
		CREATE INDEX IF NOT EXISTS entries_subject ON entries(subject,id);
		CREATE TABLE IF NOT EXISTS preferences(subject TEXT PRIMARY KEY, skill TEXT NOT NULL, instruction TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS reading_progress (
			subject_id TEXT PRIMARY KEY NOT NULL,
			chapter_number INTEGER NOT NULL CHECK (chapter_number >= 1),
			last_opened_at TEXT NOT NULL
		);`)
	if err != nil {
		return err
	}
	if err := migrateCatalog(db); err != nil {
		return err
	}

	// Run after the catalog migration so existing databases get this table too.
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS reading_positions (
			material_id INTEGER PRIMARY KEY REFERENCES materials(id) ON DELETE CASCADE,
			locator INTEGER NOT NULL DEFAULT 1 CHECK (locator >= 1),
			source_anchor TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS pdf_ink (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			material_id INTEGER NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
			page INTEGER NOT NULL CHECK (page >= 1),
			marks TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS ink_by_book ON pdf_ink(material_id, id);
		CREATE TABLE IF NOT EXISTS pdf_threads (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			material_id INTEGER NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
			version TEXT NOT NULL, page INTEGER NOT NULL, selection TEXT NOT NULL,
			rects TEXT NOT NULL, title TEXT NOT NULL,
			UNIQUE(material_id,version,page,selection,rects)
		);
		CREATE TABLE IF NOT EXISTS pdf_thread_turns (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			thread_id INTEGER NOT NULL REFERENCES pdf_threads(id) ON DELETE CASCADE,
			question TEXT NOT NULL, answer TEXT NOT NULL, details BLOB NOT NULL
		);
		CREATE INDEX IF NOT EXISTS turns_by_thread ON pdf_thread_turns(thread_id,id);
		CREATE TABLE IF NOT EXISTS pdf_pins (
			message_id INTEGER PRIMARY KEY REFERENCES message_details(message_id) ON DELETE CASCADE,
			material_id INTEGER NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
			version TEXT NOT NULL, data BLOB NOT NULL
		);
		CREATE INDEX IF NOT EXISTS pins_by_book ON pdf_pins(material_id,version);
		CREATE TABLE IF NOT EXISTS pdf_study (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			material_id INTEGER NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
			revision INTEGER NOT NULL DEFAULT 1,
			data BLOB NOT NULL
		);
		CREATE INDEX IF NOT EXISTS study_by_book ON pdf_study(material_id,id);
		CREATE TABLE IF NOT EXISTS pdf_references (
			material_id INTEGER NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
			kind TEXT NOT NULL CHECK(kind IN ('sources','annotations')),
			ordinal INTEGER NOT NULL,
			batch_id INTEGER REFERENCES pdf_ink(id) ON DELETE CASCADE,
			data TEXT NOT NULL,
			PRIMARY KEY(material_id,kind,ordinal)
		);`)
	return err
}

const catalogSchema = `
CREATE TABLE subjects (
    id TEXT PRIMARY KEY NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) > 0)
);
CREATE TABLE chapters (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    subject_id TEXT NOT NULL REFERENCES subjects(id),
    position INTEGER NOT NULL CHECK (position >= 1),
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    UNIQUE(subject_id, position),
    UNIQUE(subject_id, id)
);
CREATE TABLE materials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    subject_id TEXT NOT NULL REFERENCES subjects(id),
    filename TEXT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    media_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
    created_at TEXT NOT NULL
);
CREATE INDEX materials_subject ON materials(subject_id);
CREATE TABLE reading_progress (
    subject_id TEXT PRIMARY KEY NOT NULL,
    chapter_id INTEGER NOT NULL,
    last_opened_at TEXT NOT NULL,
    FOREIGN KEY (subject_id, chapter_id) REFERENCES chapters(subject_id, id)
);`

// migrateCatalog runs once. An unmapped old chapter aborts the migration instead of dropping progress.
func migrateCatalog(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version == 1 {
		return nil
	}
	if version != 0 {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	if _, err := tx.Exec(`ALTER TABLE reading_progress RENAME TO reading_progress_legacy;` + catalogSchema); err != nil {
		return err
	}
	for id, course := range catalog.Courses() {
		if _, err := tx.Exec(`INSERT INTO subjects(id, title) VALUES(?, ?)`, id, course.Title); err != nil {
			return err
		}
		for i, title := range course.Chapters {
			if _, err := tx.Exec(`INSERT INTO chapters(subject_id, position, title) VALUES(?, ?, ?)`, id, i+1, title); err != nil {
				return err
			}
		}
	}
	var unmapped int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM reading_progress_legacy AS p
		LEFT JOIN chapters AS c ON c.subject_id=p.subject_id AND c.position=p.chapter_number
		WHERE c.id IS NULL`).Scan(&unmapped); err != nil {
		return err
	}
	if unmapped > 0 {
		return fmt.Errorf("%d legacy reading positions refer to unknown chapters; no data migrated", unmapped)
	}
	if _, err := tx.Exec(`INSERT INTO reading_progress(subject_id, chapter_id, last_opened_at)
		SELECT p.subject_id, c.id, p.last_opened_at FROM reading_progress_legacy AS p
		JOIN chapters AS c ON c.subject_id=p.subject_id AND c.position=p.chapter_number;
		DROP TABLE reading_progress_legacy;
		PRAGMA user_version=1;`); err != nil {
		return err
	}
	return tx.Commit()
}
