package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeepSeekCompletion(t *testing.T) {
	provider, err := NewProvider("https://api.deepseek.com", "test-key", "deepseek-flash")
	if err != nil || provider.endpoint != "https://api.deepseek.com/chat/completions" {
		t.Fatalf("unexpected DeepSeek configuration: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Model     string
			Thinking  struct{ Type string }
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.Model != "deepseek-flash" || input.Thinking.Type != "disabled" || input.MaxTokens != 0 {
			t.Error("expected non-thinking DeepSeek request without the test-only token cap")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()
	provider.endpoint = server.URL
	if got, err := NewTutor(provider).Ask(t.Context(), "你好"); err != nil || got != "OK" {
		t.Fatalf("got %q: %v", got, err)
	}
}
