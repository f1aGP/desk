package reading

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"desk/internal/database"
	"desk/internal/domain"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "study.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewStore(db)
}

func TestReadingProgressSchema(t *testing.T) {
	store := newTestStore(t)

	ctx := t.Context()
	if err := store.SaveReadingProgress(ctx, "os", 1); err != nil {
		t.Fatal(err)
	}
	chapter, err := store.GetChapterContext(ctx, "os", 1)
	if err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO reading_progress (subject_id, chapter_id, last_opened_at) VALUES (?, ?, ?)`
	const opened = "2026-11-26T10:00:00Z"
	if _, err := store.db.ExecContext(ctx, insert, "os", chapter.ChapterID, opened); err == nil {
		t.Fatal("同一科目不应该有两条进度")
	}
	if _, err := store.db.ExecContext(ctx, insert, "network", chapter.ChapterID, opened); err == nil {
		t.Fatal("进度不应该能指向其他科目的章节")
	}
	if err := store.SaveReadingProgress(ctx, "network", 0); !errors.Is(err, domain.ErrMissing) {
		t.Fatalf("第 0 章应返回 ErrMissing，实际为 %v", err)
	}
	const material = `INSERT INTO materials(subject_id, filename, storage_key, media_type, size_bytes, created_at)
		VALUES (?, 'book.pdf', 'm01.pdf', 'application/pdf', 100, ?)`
	if _, err := store.db.ExecContext(ctx, material, "unknown", opened); err == nil {
		t.Fatal("教材资料不能关联不存在的科目")
	}
	if _, err := store.db.ExecContext(ctx, material, "os", opened); err != nil {
		t.Fatal(err)
	}
}

func TestSaveReadingProgressUpdatesExistingRow(t *testing.T) {
	store := newTestStore(t)

	ctx := t.Context()
	for _, chapter := range []int{1, 3} {
		if err := store.SaveReadingProgress(ctx, "os", chapter); err != nil {
			t.Fatalf("保存第 %d 章：%v", chapter, err)
		}
		var count, got int
		if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(c.position), 0) FROM reading_progress p JOIN chapters c ON c.id=p.chapter_id WHERE p.subject_id = ?`, "os").Scan(&count, &got); err != nil {
			t.Fatal(err)
		}
		if count != 1 || got != chapter {
			t.Fatalf("os 有 %d 条记录，当前第 %d 章；预期 1 条、第 %d 章", count, got, chapter)
		}
	}
}

func TestGetReadingProgress(t *testing.T) {
	store := newTestStore(t)

	ctx := t.Context()
	for subject, chapter := range map[string]int{"os": 3, "network": 1} {
		if err := store.SaveReadingProgress(ctx, subject, chapter); err != nil {
			t.Fatal(err)
		}
	}
	for subject, chapter := range map[string]int{"os": 3, "network": 1} {
		got, err := store.GetReadingProgress(ctx, subject)
		if err != nil {
			t.Fatal(err)
		}
		if got.SubjectID != subject || got.ChapterNumber != chapter {
			t.Errorf("查 %s 得到 %+v，预期第 %d 章", subject, got, chapter)
		}
		if _, err := time.Parse(time.RFC3339Nano, got.LastOpenedAt); err != nil {
			t.Errorf("最近打开时间无效：%v", err)
		}
	}
	if _, err := store.GetReadingProgress(ctx, "database"); !errors.Is(err, domain.ErrMissing) {
		t.Fatalf("从未保存进度时应返回 ErrMissing，实际为 %v", err)
	}
}

func TestMigrateReadingProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	const opened = "2026-11-26T10:00:00Z"
	_, err = db.Exec(`CREATE TABLE reading_progress(subject_id TEXT PRIMARY KEY,chapter_number INTEGER NOT NULL,last_opened_at TEXT NOT NULL);
		INSERT INTO reading_progress VALUES('os',3,?);`, opened)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	db, err = database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewStore(db)
	ctx := t.Context()
	old, err := store.GetReadingProgress(ctx, "os")
	if err != nil || old.ChapterNumber != 3 || old.ChapterID <= 0 || old.LastOpenedAt != opened {
		t.Fatalf("旧进度迁移失败：%+v, %v", old, err)
	}
	if _, err := db.Exec(`UPDATE chapters SET position=99 WHERE id=?`, old.ChapterID); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	got, err := NewStore(second).GetReadingProgress(ctx, "os")
	if err != nil || got.ChapterID != old.ChapterID || got.ChapterNumber != 99 {
		t.Fatalf("章节换序不应改写关联，重开库不应重新播种：%+v, %v", got, err)
	}
}
