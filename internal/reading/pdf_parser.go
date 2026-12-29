package reading

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed pdf_pages.py
var pageWorker string

//go:embed pdf_index.py
var indexWorker string

var sharedPDF = pageWorker + "\n" + indexWorker + "\n"

//go:embed parse_pdf.py
var pdfWorker string

var pdfParseSlot = make(chan struct{}, 1)

// ParsePDF publishes the local parse artifacts only when the worker completes.
// A failed parse does not remove the original PDF.
func ParsePDF(ctx context.Context, dir string, material Material) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	select {
	case pdfParseSlot <- struct{}{}:
		defer func() { <-pdfParseSlot }()
	case <-ctx.Done():
		return ctx.Err()
	}

	source, err := filepath.Abs(filepath.Join(dir, material.storageKey))
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(source), ".parse-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	cmd := exec.CommandContext(ctx, pdfPython(), "-c", sharedPDF+pdfWorker, source)
	cmd.Dir = work
	if _, err := cmd.Output(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failure, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("PDF worker: %w: %s", err, failure.Stderr)
		}
		return fmt.Errorf("start PDF worker: %w", err)
	}
	if _, err := os.Stat(filepath.Join(work, "pages.json")); err != nil {
		return fmt.Errorf("read PDF worker output: %w", err)
	}
	return os.Rename(work, source+".parsed")
}

func pdfPython() string {
	if path := os.Getenv("DESK_PDF_PYTHON"); path != "" {
		return path
	}
	path, err := filepath.Abs(".venv/bin/python")
	if err == nil {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return "python3"
}
