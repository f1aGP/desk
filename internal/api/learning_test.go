package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"desk/internal/agent"
	"desk/internal/memory"
)

type mockModelMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func TestChapterTurn(t *testing.T) {
	const quote = "让 CPU 在多个进程之间切换。"
	received := make(chan []mockModelMessage, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []mockModelMessage }
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Errorf("unexpected provider request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- request.Messages
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": mockModelMessage{Role: "assistant", Content: "每个进程轮流获得一小段 CPU 时间。"}}}})
	}))
	defer model.Close()
	provider, err := agent.NewProvider(model.URL+"/v1", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewRouter(newTestDB(t), provider, t.TempDir())
	turn := func(t *testing.T, body map[string]any, want int) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/subjects/os/turn", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status = %d, want %d: %s", w.Code, want, w.Body.String())
		}
		return w
	}
	request := func() []mockModelMessage {
		select {
		case sent := <-received:
			return sent
		default:
			t.Fatal("no model request")
			return nil
		}
	}
	first := turn(t, map[string]any{"chapter": 3, "selection": quote}, http.StatusOK)
	sent := request()
	var input map[string]any
	if len(sent) != 2 || sent[1].Role != "user" || json.Unmarshal([]byte(sent[1].Content), &input) != nil {
		t.Fatalf("unexpected messages: %+v", sent)
	}
	if input["chapter"] != float64(3) || input["chapter_title"] != "调度与同步" || input["selection"] != quote || input["question"] != "请讲解这段选中的文字。" {
		t.Fatalf("unexpected chapter input: %v", input)
	}
	var state memory.State
	if err := json.Unmarshal(first.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Messages) != 2 || state.Messages[0].Text != input["question"] || state.Messages[1].Role != "assistant" {
		t.Fatalf("unexpected stored turn: %+v", state.Messages)
	}

	// The next request receives the new chapter, not the previous selection.
	turn(t, map[string]any{"chapter": 1, "text": "本章讲什么？"}, http.StatusOK)
	sent = request()
	last := sent[len(sent)-1].Content
	if !strings.Contains(last, "操作系统概述") || strings.Contains(last, "selection") {
		t.Fatalf("unexpected new chapter: %s", last)
	}
	for _, m := range sent {
		if strings.Contains(m.Content, quote) {
			t.Fatalf("previous selection was reused: %+v", sent)
		}
	}

	// The earlier subject-only request shape still works.
	turn(t, map[string]any{"text": "我该从哪里开始？"}, http.StatusOK)
	sent = request()
	if got := sent[len(sent)-1].Content; got != "我该从哪里开始？" {
		t.Fatalf("unexpected subject-only message: %q", got)
	}

	for _, body := range []map[string]any{
		{"chapter": 0, "text": "章节无效"},
		{"chapter": 99, "text": "章节无效"},
		{"selection": quote},
		{"chapter": 1, "selection": strings.Repeat("字", 2001)},
	} {
		turn(t, body, http.StatusBadRequest)
	}
	if len(received) != 0 {
		t.Fatal("provider called for rejected input")
	}
}
