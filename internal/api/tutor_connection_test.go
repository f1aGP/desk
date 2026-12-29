package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"desk/internal/agent"
)

func TestTutorConnection(t *testing.T) {
	const path = "/api/tutor/test"
	var calls, status atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var input struct {
			Model           string
			Messages        []mockModelMessage
			MaxTokens       int `json:"max_tokens"`
			Tools, Thinking json.RawMessage
			Stream          bool
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer mock-key" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "fake-model" || len(input.Messages) != 2 ||
			input.Messages[1].Content != "请只回复：连接成功" || input.MaxTokens != 16 || input.Tools != nil || input.Thinking != nil || input.Stream {
			t.Error("unexpected connection probe")
		}
		code := int(status.Load())
		if code >= 400 {
			http.Error(w, "sensitive upstream error: mock-key", code)
			return
		}
		if code == 200 {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"连接成功"}}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":" "}}]}`)
	}))
	defer upstream.Close()
	provider, err := agent.NewProvider(upstream.URL+"/v1", "mock-key", "fake-model")
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	router := NewRouter(db, nil, t.TempDir())
	post := func(req *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != want || rr.Header().Get("Cache-Control") != "no-store" || strings.Contains(rr.Body.String(), "mock-key") {
			t.Fatalf("status=%d, want=%d, body=%s", rr.Code, want, rr.Body)
		}
		return rr
	}
	post(httptest.NewRequest("POST", path, nil), 503)
	router = NewRouter(db, provider, t.TempDir())
	cross := httptest.NewRequest("POST", path, nil)
	cross.Header.Set("Origin", "https://other.example")
	post(cross, 403)
	custom := httptest.NewRequest("POST", path, strings.NewReader(`{"api_key":"mock-key","base_url":"https://other.example"}`))
	custom.Header.Set("Content-Type", "application/json")
	post(custom, 400)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	post(httptest.NewRequestWithContext(ctx, "POST", path, nil), 504)
	if calls.Load() != 0 {
		t.Fatal("rejected probes must not call the provider")
	}

	status.Store(200)
	rr := post(httptest.NewRequest("POST", path, nil), 200)
	var result struct {
		OK       bool   `json:"ok"`
		Duration *int64 `json:"duration_ms"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil || !result.OK || result.Duration == nil || *result.Duration < 0 || calls.Load() != 1 {
		t.Fatalf("bad probe response: %v %s", err, rr.Body)
	}
	for _, tc := range []struct {
		upstream, want int
		hint           string
	}{
		{401, 502, "认证失败"}, {402, 502, "余额不足"}, {429, 502, "过于频繁"},
		{422, 502, "模型名称"}, {504, 504, "连接超时"}, {500, 502, "调用失败"}, {0, 502, "调用失败"},
	} {
		status.Store(int32(tc.upstream))
		rr := post(httptest.NewRequest("POST", path, nil), tc.want)
		if !strings.Contains(rr.Body.String(), tc.hint) {
			t.Errorf("upstream %d: %s", tc.upstream, rr.Body)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM messages) + (SELECT COUNT(*) FROM entries)`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("connection test changed learning records: %d, %v", count, err)
	}
}
