package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"desk/internal/database"
	"desk/internal/reading"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "study.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAPIOnlyAndSameOrigin(t *testing.T) {
	router := NewRouter(newTestDB(t), nil, t.TempDir())
	for _, tc := range []struct {
		method, path, origin string
		want                 int
	}{
		{http.MethodGet, "/", "", http.StatusNotFound},
		{http.MethodGet, "/api/subjects/os/session", "http://example.com", http.StatusOK},
		{http.MethodPost, "/api/subjects", "https://other.example", http.StatusForbidden},
		{http.MethodPost, "/api/subjects/os/materials", "https://other.example", http.StatusForbidden},
		{http.MethodGet, "/api/subjects/os/session", "https://other.example", http.StatusForbidden},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Origin", tc.origin)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Errorf("%s %s (%s): got %d, want %d", tc.method, tc.path, tc.origin, res.Code, tc.want)
		}
	}
}

func TestChapterContext(t *testing.T) {
	db := newTestDB(t)
	router := NewRouter(db, nil, t.TempDir())
	// Change the database after constructing the router, proving it queries live data.
	if _, err := db.Exec(`UPDATE chapters SET title='新章节名' WHERE subject_id='os' AND position=3`); err != nil {
		t.Fatal(err)
	}
	const prefix = "/api/subjects/"
	tests := []struct {
		name string
		path string
		want int
	}{
		{"找到章节", "os/chapters/3/context", http.StatusOK},
		{"章节不是正整数", "os/chapters/abc/context", http.StatusBadRequest},
		{"章节从 1 开始", "os/chapters/0/context", http.StatusBadRequest},
		{"章节不存在", "os/chapters/999/context", http.StatusNotFound},
		{"科目不存在", "unknown/chapters/1/context", http.StatusNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, prefix+tc.path, nil)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("状态码 = %d，期待 %d；响应：%s", res.Code, tc.want, res.Body.String())
			}
			if tc.want != http.StatusOK {
				return
			}
			var got struct {
				SubjectID    string `json:"subject_id"`
				SubjectTitle string `json:"subject_title"`
				ChapterID    int64  `json:"chapter_id"`
				Chapter      int    `json:"chapter"`
				ChapterTitle string `json:"chapter_title"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
				t.Fatalf("响应不是预期的 JSON：%v", err)
			}
			if got.SubjectID != "os" || got.SubjectTitle != "操作系统" ||
				got.ChapterID <= 0 || got.Chapter != 3 || got.ChapterTitle != "新章节名" {
				t.Errorf("响应 = %+v，期待 os / 操作系统 / 3 / 新章节名", got)
			}
		})
	}
}

func TestCreateSubject(t *testing.T) {
	db := newTestDB(t)
	router := NewRouter(db, nil, t.TempDir())
	post := func(body, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/subjects", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	res := post(`{"title":"  编译原理  "}`, "application/json")
	var subject reading.Subject
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &subject) != nil || subject.ID == "" || subject.Title != "编译原理" {
		t.Fatalf("create subject = %d %s", res.Code, res.Body)
	}
	if title, err := reading.NewStore(db).GetSubjectTitle(t.Context(), subject.ID); err != nil || title != subject.Title {
		t.Fatalf("created subject not stored: %q, %v", title, err)
	}
	if r := post(`{"title":"   "}`, "application/json"); r.Code != http.StatusBadRequest {
		t.Fatalf("blank = %d", r.Code)
	}
	if r := post(`{"title":`, "application/json"); r.Code != http.StatusBadRequest {
		t.Fatalf("malformed = %d", r.Code)
	}
	if r := post(`title=example`, "application/x-www-form-urlencoded"); r.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON = %d", r.Code)
	}
}

func TestReadingProgress(t *testing.T) {
	db := newTestDB(t)
	router := NewRouter(db, nil, t.TempDir())
	get := func(subject string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/subjects/"+subject+"/progress", nil))
		return response
	}
	if r := get("unknown"); r.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d %s", r.Code, r.Body)
	}
	if r := get("os"); r.Code != http.StatusOK || r.Body.String() != `{"progress":null}` {
		t.Fatalf("unread = %d %s", r.Code, r.Body)
	}
	if err := reading.NewStore(db).SaveReadingProgress(t.Context(), "os", 3); err != nil {
		t.Fatal(err)
	}
	r := get("os")
	var got struct {
		Progress *reading.ReadingProgress `json:"progress"`
	}
	if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &got) != nil || got.Progress == nil || got.Progress.ChapterNumber != 3 || got.Progress.ChapterID <= 0 {
		t.Fatalf("saved = %d %s", r.Code, r.Body)
	}
}
