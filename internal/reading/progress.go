package reading

import (
	"context"
	"time"

	"desk/internal/domain"
)

func (s *Store) SaveReadingProgress(ctx context.Context, subject string, chapter int) error {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO reading_progress (subject_id, chapter_id, last_opened_at)
		SELECT subject_id, id, ? FROM chapters WHERE subject_id=? AND position=?
		ON CONFLICT(subject_id) DO UPDATE SET
			chapter_id = excluded.chapter_id,
			last_opened_at = excluded.last_opened_at`,
		time.Now().UTC().Format(time.RFC3339Nano), subject, chapter)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows == 0 {
		return domain.ErrMissing
	}
	return err
}

// GetReadingProgress returns domain.ErrMissing when the subject has no saved position.
func (s *Store) GetReadingProgress(ctx context.Context, subject string) (ReadingProgress, error) {
	var progress ReadingProgress
	err := s.db.QueryRowContext(ctx, `
		SELECT p.subject_id, p.chapter_id, c.position, p.last_opened_at
		FROM reading_progress p JOIN chapters c ON c.id=p.chapter_id WHERE p.subject_id=?`, subject).
		Scan(&progress.SubjectID, &progress.ChapterID, &progress.ChapterNumber, &progress.LastOpenedAt)
	return progress, mapNoRows(err)
}
