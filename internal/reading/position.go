package reading

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"desk/internal/domain"
)

func (s *Store) SaveReadingPosition(ctx context.Context, subject string, position ReadingPosition) error {
	if position.Locator < 1 || len(position.SourceAnchor) > 128 {
		return domain.InvalidInput("无效的阅读位置")
	}
	if _, err := s.PDF(ctx, subject, position.MaterialID); err != nil {
		return err
	}
	position.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO reading_positions (material_id, locator, source_anchor, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(material_id) DO UPDATE SET
			locator = excluded.locator,
			source_anchor = excluded.source_anchor,
			updated_at = excluded.updated_at`,
		position.MaterialID, position.Locator, position.SourceAnchor, position.UpdatedAt)
	return err
}

func (s *Store) GetReadingPosition(ctx context.Context, subject string, id int64) (ReadingPosition, error) {
	if _, err := s.PDF(ctx, subject, id); err != nil {
		return ReadingPosition{}, err
	}
	p := ReadingPosition{MaterialID: id, Locator: 1}
	err := s.db.QueryRowContext(ctx, `SELECT locator, source_anchor, updated_at
		FROM reading_positions WHERE material_id=?`, id).Scan(&p.Locator, &p.SourceAnchor, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	return p, err
}
