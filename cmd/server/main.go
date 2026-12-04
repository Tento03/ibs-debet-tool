package main

import (
	"log"
	"net/http"
	"os"

	"ibs-debet-tool/internal/api"
	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/store"
)

func main() {
	if err := config.LoadEnvIfExists(".env"); err != nil {
		log.Fatalf("gagal membaca .env: %v", err)
	}
	path := os.Getenv("CONFIG")
	if path == "" {
		path = "config.json"
	}
	cfg, err := config.Load(path)
	if err != nil {
		log.Fatalf("gagal memuat config: %v", err)
	}
	st, err := store.Open(cfg.SQLitePath)
	if err != nil {
		log.Fatalf("gagal membuka SQLite: %v", err)
	}
	defer st.Close()

	mux := http.NewServeMux()
	api.NewHandler(cfg, st, nil).Register(mux)

	// Frontend statis (hasil `next build` dengan output: 'export').
	if _, err := os.Stat("web/out"); err == nil {
		mux.Handle("/", http.FileServer(http.Dir("web/out")))
	}

	log.Printf("mendengarkan di http://%s (khusus LAN/VPN, jangan diekspos ke internet)", cfg.Listen)
	log.Fatal(http.ListenAndServe(cfg.Listen, mux))
}
