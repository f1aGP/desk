package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/reading"
)

func TestPDFReader(t *testing.T) {
	db, dir := newTestDB(t), t.TempDir()
	store := reading.NewStore(db)
	router := NewRouter(db, nil, dir)
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/subjects/"+path, nil)
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if res := get("os/materials/latest"); res.Code != 200 || res.Body.String() != `{"material":null}` {
		t.Fatalf("empty catalog: %d %s", res.Code, res.Body)
	}
	for _, name := range []string{"older.pdf", "current.pdf"} {
		if _, err := store.SavePDF(context.Background(), dir, "os", name, strings.NewReader("%PDF-1.7\n")); err != nil {
			t.Fatal(err)
		}
	}
	var key string
	var id int64
	if err := db.QueryRow(`SELECT id,storage_key FROM materials WHERE filename='current.pdf'`).Scan(&id, &key); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("materials/%d", id)
	blocks := filepath.Join(dir, key+".parsed", "blocks")
	if err := os.MkdirAll(blocks, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocks, "2.json"), []byte(`[
	 {"id":1,"rect":[0.1,0.1,0.4,0.15],"text":"before"},
	 {"id":2,"rect":[0.1,0.2,0.4,0.3],"text":"anchored paragraph"},
	 {"id":3,"rect":[0.1,0.38,0.4,0.42],"text":"after"},
	 {"id":4,"rect":[0.52,0.25,0.92,0.37],"text":"other column"},
	 {"id":5,"rect":[0.1,0.9,0.4,0.92],"text":"distant footer"}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path string
		want int
		has  []string
		not  []string
	}{
		{"os/materials", 200, []string{`"materials":[`, "current.pdf", "older.pdf"}, []string{key}},
		{"architecture/materials", 200, []string{`{"materials":[]}`}, nil},
		{"unknown/materials", 404, nil, nil},
		{"os/materials/latest", 200, []string{"current.pdf"}, []string{"older.pdf", key}},
		{"unknown/materials/latest", 404, nil, nil},
		{"os/" + path + "/pages/2", 200, []string{`"rect"`}, []string{"anchored paragraph"}},
		{"os/" + path + "/pages/2/nearby/2", 200, []string{"before", "anchored paragraph", "after", `"anchor_id":2`}, []string{"other column", "distant footer"}},
		{"os/" + path + "/pages/2/nearby/99", 404, nil, nil},
		{"os/" + path + "/pages/1", 404, nil, nil},
		{"os/" + path + "/pages/0", 400, nil, nil},
		{"architecture/" + path + "/file", 404, nil, nil},
		{"architecture/" + path + "/pages/2/nearby/2", 404, nil, nil},
	} {
		res := get(test.path)
		if res.Code != test.want {
			t.Errorf("%s: %d, want %d: %s", test.path, res.Code, test.want, res.Body)
		}
		for _, text := range test.has {
			if !strings.Contains(res.Body.String(), text) {
				t.Errorf("%s: missing %q", test.path, text)
			}
		}
		for _, text := range test.not {
			if strings.Contains(res.Body.String(), text) {
				t.Errorf("%s: leaked %q", test.path, text)
			}
		}
	}
	if res := get("os/"+path+"/file", "Range", "bytes=0-4"); res.Code != 206 || res.Body.String() != "%PDF-" {
		t.Fatalf("range read: %d %s", res.Code, res.Body)
	}
	if res := get("os/"+path+"/file", "Origin", "https://other.example"); res.Code != 403 {
		t.Fatalf("cross-origin read: %d", res.Code)
	}
}
