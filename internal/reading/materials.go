package reading

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxPDFBytes = 32 << 20

var (
	ErrInvalidPDF  = errors.New("需要 PDF 文件和文件名")
	ErrPDFTooLarge = errors.New("PDF 超过大小限制")
)

// SavePDF stores the file in a private directory and records it in SQLite.
// It checks the PDF signature, not the validity of the document's contents.
func (s *Store) SavePDF(ctx context.Context, dir, subjectID, filename string, src io.Reader) (_ Material, err error) {
	if _, err := s.GetSubjectTitle(ctx, subjectID); err != nil {
		return Material{}, err
	}
	filename = filepath.Base(strings.TrimSpace(strings.ReplaceAll(filename, "\\", "/")))
	if filename == "." || filename == "/" || filename == ".." {
		return Material{}, ErrInvalidPDF
	}
	reader := bufio.NewReader(src)
	header, err := reader.Peek(len("%PDF-"))
	if err != nil && !errors.Is(err, io.EOF) {
		return Material{}, err
	}
	if string(header) != "%PDF-" {
		return Material{}, ErrInvalidPDF
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return Material{}, fmt.Errorf("create material directory: %w", err)
	}
	file, err := os.CreateTemp(dir, "material-*.pdf")
	if err != nil {
		return Material{}, fmt.Errorf("create material file: %w", err)
	}
	defer func() {
		if err != nil {
			if removeErr := os.Remove(file.Name()); removeErr != nil {
				err = errors.Join(err, fmt.Errorf("remove incomplete material: %w", removeErr))
			}
		}
	}()

	size, copyErr := io.Copy(file, io.LimitReader(reader, MaxPDFBytes+1))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return Material{}, fmt.Errorf("write material file: %w", err)
	}
	if size > MaxPDFBytes {
		return Material{}, ErrPDFTooLarge
	}

	material := Material{
		SubjectID: subjectID, Filename: filename, MediaType: "application/pdf",
		SizeBytes: size, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		storageKey: filepath.Base(file.Name()),
	}
	err = s.db.QueryRowContext(ctx, `INSERT INTO materials(subject_id, filename, storage_key, media_type, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, material.SubjectID, material.Filename, material.storageKey,
		material.MediaType, material.SizeBytes, material.CreatedAt).Scan(&material.ID)
	if err != nil {
		return Material{}, fmt.Errorf("insert material: %w", err)
	}
	return material, nil
}
