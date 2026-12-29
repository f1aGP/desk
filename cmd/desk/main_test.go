package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"desk/internal/agent"
)

func TestModelProvider(t *testing.T) {
	for _, key := range []string{"LLM_BASE_URL", "LLM_MODEL", "LLM_API_KEY", "DEEPSEEK_API_KEY", "DEEPSEEK_MODEL"} {
		t.Setenv(key, "")
	}
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	if p, err := modelProvider(); err != nil || p != nil {
		t.Fatal("expected demo mode with empty configuration")
	}
	t.Setenv("DEEPSEEK_API_KEY", "test-only")
	if p, err := modelProvider(); err != nil || p == nil {
		t.Fatalf("expected DeepSeek environment configuration: %v", err)
	}
	t.Setenv("DEEPSEEK_API_KEY", "")
	dir, err := os.UserConfigDir()
	if err != nil || (dir != home && dir != filepath.Join(home, "Library", "Application Support")) {
		t.Fatalf("expected isolated user config directory, got %q: %v", dir, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "desk"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "desk", "deepseek.key"), []byte("test-only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := modelProvider(); err != nil || p == nil {
		t.Fatalf("expected local DeepSeek configuration: %v", err)
	}
	t.Setenv("DEEPSEEK_API_KEY", "private-test-key")
	custom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("custom provider inherited a DeepSeek key")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer custom.Close()
	t.Setenv("LLM_BASE_URL", custom.URL)
	t.Setenv("LLM_MODEL", "custom")
	p, err := modelProvider()
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.NewTutor(p).CheckConnection(t.Context()); err != nil {
		t.Fatal(err)
	}
}
