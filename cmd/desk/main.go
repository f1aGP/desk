package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"desk/internal/agent"
	"desk/internal/api"
	"desk/internal/database"
)

func main() {
	db, err := database.OpenLocal()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	provider, err := modelProvider()
	if err != nil {
		log.Fatal(err)
	}
	addr := net.JoinHostPort("127.0.0.1", setting("DESK_PORT", "8080"))
	server := &http.Server{
		Addr: addr, Handler: api.NewRouter(db, provider, "data/materials"),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second,
	}
	log.Printf("Desk API: http://%s (demo=%t, pdf=Eino, strict=%t)", addr, provider == nil, provider.StrictPDF())
	log.Fatal(server.ListenAndServe())
}

func modelProvider() (*agent.Provider, error) {
	// A custom endpoint must never inherit a DeepSeek credential.
	if base, name := os.Getenv("LLM_BASE_URL"), os.Getenv("LLM_MODEL"); base != "" || name != "" {
		return agent.NewProvider(base, os.Getenv("LLM_API_KEY"), name)
	}
	key := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY"))
	if dir, err := os.UserConfigDir(); key == "" && err == nil {
		// Keep the optional local secret outside the repository and Vite's web root.
		data, err := os.ReadFile(filepath.Join(dir, "desk", "deepseek.key"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		key = strings.TrimSpace(string(data))
	}
	if key == "" {
		return nil, nil
	}
	return agent.NewProvider("https://api.deepseek.com", key, setting("DEEPSEEK_MODEL", "deepseek-flash"))
}

func setting(name, fallback string) string {
	if s := os.Getenv(name); s != "" {
		return s
	}
	return fallback
}
