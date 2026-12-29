package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"desk/internal/agent"
	"desk/internal/memory"
)

func TestTutorAskRoute(t *testing.T) {
	requests := make(chan []mockModelMessage, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []mockModelMessage `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) != 2 || len(input.Tools) != 0 {
			t.Error("unexpected tutor model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- input.Messages
		if input.Messages[1].Content == "模型失败" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"这是一条回信。"}}]}`))
	}))
	defer upstream.Close()
	provider, err := agent.NewProvider(upstream.URL+"/v1", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	router := NewRouter(db, provider, t.TempDir())
	post := func(router http.Handler, subject, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/subjects/"+subject+"/tutor/ask", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status = %d, want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}

	post(router, "os", `{"question":" "}`, http.StatusBadRequest)
	post(router, "os", `{"text":"字段错误"}`, http.StatusBadRequest)
	post(router, "unknown", `{"question":"你好"}`, http.StatusNotFound)
	post(NewRouter(db, nil, t.TempDir()), "os", `{"question":"你好"}`, http.StatusServiceUnavailable)
	if len(requests) != 0 {
		t.Fatal("model called for rejected request")
	}

	w := post(router, "os", `{"question":" 什么是进程？ "}`, http.StatusOK)
	var reply struct{ Answer string }
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || reply.Answer != "这是一条回信。" {
		t.Fatalf("unexpected reply: %s", w.Body.String())
	}
	if sent := <-requests; sent[0].Role != "system" || sent[1] != (mockModelMessage{Role: "user", Content: "什么是进程？"}) {
		t.Fatalf("unexpected messages: %+v", sent)
	}
	post(router, "os", `{"question":"模型失败"}`, http.StatusBadGateway)
	state, err := memory.NewStore(db).State(t.Context(), "os", 10)
	if err != nil || len(state.Messages) != 0 {
		t.Fatalf("tutor should not save history: %+v, %v", state.Messages, err)
	}
}
