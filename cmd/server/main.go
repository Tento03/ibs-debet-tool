package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/store"
)

func main() {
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
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "ok"})
	})
	// Daftar profil cabang, TANPA password (F-05).
	mux.HandleFunc("GET /api/branches", func(w http.ResponseWriter, r *http.Request) {
		type view struct {
			Name     string  `json:"name"`
			Label    string  `json:"label"`
			Host     string  `json:"host"`
			Database string  `json:"database"`
			PerPPN   float64 `json:"per_ppn"`
		}
		out := []view{}
		for _, b := range cfg.Branches {
			out = append(out, view{b.Name, b.Label, b.Host, b.Database, b.PerPPN})
		}
		writeJSON(w, out)
	})
	// Frontend statis (hasil `next build` dengan output: 'export').
	if _, err := os.Stat("web/out"); err == nil {
		mux.Handle("/", http.FileServer(http.Dir("web/out")))
	}

	log.Printf("mendengarkan di http://%s (khusus LAN/VPN, jangan diekspos ke internet)", cfg.Listen)
	log.Fatal(http.ListenAndServe(cfg.Listen, mux))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
