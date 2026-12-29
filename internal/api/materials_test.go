package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/reading"
)

func TestUploadMaterial(t *testing.T) {
	t.Setenv("DESK_PDF_PYTHON", filepath.Join(t.TempDir(), "missing-python"))
	db := newTestDB(t)
	dir := t.TempDir()
	router := NewRouter(db, nil, dir)
	const pdf = "%PDF-1.7\n%%EOF\n"
	for _, tc := range []struct {
		name, subject, field, content string
		want                          int
	}{
		{"valid", "os", "file", pdf, http.StatusCreated},
		{"unknown subject", "unknown", "file", pdf, http.StatusNotFound},
		{"missing file", "os", "other", pdf, http.StatusBadRequest},
		{"invalid header", "os", "file", "not a PDF", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, materialRequest(t, tc.subject, tc.field, tc.content))
			if res.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", res.Code, tc.want, res.Body)
			}
			if tc.want != http.StatusCreated {
				return
			}
			var got struct {
				reading.Material
				ParseStatus string `json:"parse_status"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.ParseStatus != "failed" {
				t.Fatalf("missing Python must report failed parsing, got %q", got.ParseStatus)
			}
			if got.ID <= 0 || got.SubjectID != "os" || got.Filename != "book.pdf" || got.SizeBytes != int64(len(pdf)) {
				t.Fatalf("unexpected material: %+v", got)
			}
			var key string
			if err := db.QueryRow(`SELECT storage_key FROM materials WHERE id=?`, got.ID).Scan(&key); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(dir, key)); err != nil || string(data) != pdf {
				t.Fatalf("saved file: %q, %v", data, err)
			}
		})
	}
}

func TestUploadMaterialRejectsOversizedBody(t *testing.T) {
	router := NewRouter(newTestDB(t), nil, t.TempDir())
	// A streaming reader simulates a multipart body without allocating the oversize payload.
	req := materialRequest(t, "os", "file", "%PDF-1.7\n")
	prefix, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	end := bytes.LastIndex(prefix, []byte("\r\n--"))
	if end < 0 {
		t.Fatal("missing closing multipart boundary")
	}
	req.ContentLength = -1
	req.Body = io.NopCloser(io.MultiReader(bytes.NewReader(prefix[:end]), io.LimitReader(repeatByte{}, maxUploadBytes), bytes.NewReader(prefix[end:])))
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413: %s", res.Code, res.Body)
	}
}

type repeatByte struct{}

func (repeatByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func materialRequest(t *testing.T, subject, field, content string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile(field, "book.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(file, strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/subjects/"+subject+"/materials", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}
