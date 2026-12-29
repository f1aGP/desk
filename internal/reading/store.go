package reading

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"desk/internal/domain"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) CreateSubject(ctx context.Context, title string) (Subject, error) {
	subject := Subject{ID: strings.ToLower(rand.Text()), Title: title}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO subjects(id, title) VALUES(?, ?)`, subject.ID, subject.Title); err != nil {
		return Subject{}, err
	}
	return subject, nil
}

func (s *Store) GetSubjectTitle(ctx context.Context, id string) (string, error) {
	var title string
	err := s.db.QueryRowContext(ctx, `SELECT title FROM subjects WHERE id=?`, id).Scan(&title)
	return title, mapNoRows(err)
}

func (s *Store) GetChapterContext(ctx context.Context, subject string, position int) (ChapterContext, error) {
	var chapter ChapterContext
	err := s.db.QueryRowContext(ctx, `SELECT s.id,s.title,c.id,c.position,c.title
		FROM chapters c JOIN subjects s ON s.id=c.subject_id WHERE c.subject_id=? AND c.position=?`, subject, position).
		Scan(&chapter.SubjectID, &chapter.SubjectTitle, &chapter.ChapterID, &chapter.Chapter, &chapter.ChapterTitle)
	return chapter, mapNoRows(err)
}

const materialFields = `id, subject_id, filename, media_type, size_bytes, created_at, storage_key`

func scanMaterial(row interface{ Scan(...any) error }) (Material, error) {
	var m Material
	err := row.Scan(&m.ID, &m.SubjectID, &m.Filename, &m.MediaType, &m.SizeBytes, &m.CreatedAt, &m.storageKey)
	return m, mapNoRows(err)
}

func (s *Store) ListPDFs(ctx context.Context, subject string) ([]Material, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+materialFields+` FROM materials
		WHERE subject_id=? AND media_type='application/pdf' ORDER BY id DESC`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	materials := []Material{}
	for rows.Next() {
		m, err := scanMaterial(rows)
		if err != nil {
			return nil, err
		}
		materials = append(materials, m)
	}
	return materials, rows.Err()
}

func (s *Store) LatestPDF(ctx context.Context, subject string) (Material, error) {
	return scanMaterial(s.db.QueryRowContext(ctx, `SELECT `+materialFields+` FROM materials
		WHERE subject_id=? AND media_type='application/pdf' ORDER BY id DESC LIMIT 1`, subject))
}

func (s *Store) PDF(ctx context.Context, subject string, id int64) (Material, error) {
	return scanMaterial(s.db.QueryRowContext(ctx, `SELECT `+materialFields+` FROM materials
		WHERE subject_id=? AND id=? AND media_type='application/pdf'`, subject, id))
}

func mapNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrMissing
	}
	return err
}
