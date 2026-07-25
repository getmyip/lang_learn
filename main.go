package main

import (
	"embed"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gorilla/mux"

	"lang_learn/internal/api"
	"lang_learn/internal/config"
	"lang_learn/internal/db"
	"lang_learn/internal/enrich"
	"lang_learn/internal/github"
	"lang_learn/internal/ollama"
)

//go:embed web/*
var webFS embed.FS

func main() {
	configPath := flag.String("c", "config.json", "path to config.json")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(cfg.DB), 0o755); err != nil {
		log.Fatal(err)
	}

	database, err := db.Open(cfg.DB)
	if err != nil {
		log.Fatal(err)
	}
	defer database.Close()

	ol := ollama.New(cfg.Ollama.BaseURL, cfg.Ollama.Model)
	en := enrich.New(database, ol)
	gh := github.New()
	server := api.New(database, gh, en, ol)

	r := mux.NewRouter()
	server.Routes(r)

	static, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	r.PathPrefix("/").Handler(http.FileServer(http.FS(static)))

	addr := cfg.Addr()
	log.Printf("词境 listening on %s", cfg.ListenURL())
	log.Printf("config=%s db=%s ollama=%s model=%s", *configPath, cfg.DB, cfg.Ollama.BaseURL, cfg.Ollama.Model)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatal(err)
	}
}
