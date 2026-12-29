package reading

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"

	"desk/internal/domain"
)

// Service coordinates catalog queries and the files in the material directory.
type Service struct {
	store *Store
	dir   string
}

func NewService(store *Store, dir string) *Service {
	return &Service{store: store, dir: dir}
}

// ImportPDF keeps the original available even if local extraction fails.
func (s *Service) ImportPDF(ctx context.Context, subject, name string, src io.Reader) (ImportResult, error) {
	m, err := s.store.SavePDF(ctx, s.dir, subject, name, src)
	if err != nil {
		return ImportResult{}, err
	}
	result := ImportResult{Material: m, ParseStatus: "ready"}
	if err := ParsePDF(ctx, s.dir, m); err != nil {
		result.ParseStatus = "failed"
		log.Printf("parse material %d: %v", m.ID, err)
	}
	return result, nil
}

// LatestPDF distinguishes an unknown subject from one without a textbook.
func (s *Service) LatestPDF(ctx context.Context, subject string) (*Material, error) {
	if _, err := s.store.GetSubjectTitle(ctx, subject); err != nil {
		return nil, err
	}
	m, err := s.store.LatestPDF(ctx, subject)
	if errors.Is(err, domain.ErrMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// Document binds a verified material to its storage directory. No file is held open.
type Document struct {
	Filename string
	id       int64
	path     string
	store    *Store
}

func (s *Service) Document(ctx context.Context, subject string, id int64) (*Document, error) {
	m, err := s.store.PDF(ctx, subject, id)
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(m.storageKey) || filepath.Base(m.storageKey) != m.storageKey {
		return nil, fmt.Errorf("invalid material storage key")
	}
	return &Document{id: m.ID, Filename: m.Filename, path: filepath.Join(s.dir, m.storageKey), store: s.store}, nil
}

// ConversationKey keeps PDF questions separate from the collection's legacy subject history.
func (d *Document) ConversationKey() string { return fmt.Sprintf("pdf:%d", d.id) }

// Anchors exposes only coordinates; text is fetched explicitly via Nearby.
func (d *Document) Anchors(page int) ([]PDFAnchor, error) {
	blocks, err := d.blocks(page)
	if err != nil {
		return nil, err
	}
	anchors := make([]PDFAnchor, 0, len(blocks))
	for _, block := range blocks {
		anchors = append(anchors, block.PDFAnchor)
	}
	return anchors, nil
}

func (d *Document) Nearby(page, blockID int) (Passage, error) {
	blocks, err := d.blocks(page)
	if err != nil {
		return Passage{}, err
	}
	nearby, err := NearbyPDFBlocks(blocks, blockID)
	if err != nil {
		return Passage{}, err
	}
	return Passage{MaterialID: d.id, Page: page, AnchorID: blockID, Blocks: nearby}, nil
}
