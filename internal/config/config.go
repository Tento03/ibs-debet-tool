package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// Branch mendefinisikan profil cabang + jenis nota sesuai PRD v0.2 bagian 7.
type Branch struct {
	Name             string            `json:"name"`
	Label            string            `json:"label"`
	Host             string            `json:"host"`
	Port             int               `json:"port"`
	Database         string            `json:"database"`
	User             string            `json:"user"`
	PasswordEnv      string            `json:"password_env"`
	DcsPrefix        string            `json:"dcs_prefix"`
	SubID            int               `json:"sub_id"`
	PerPPN           float64           `json:"per_ppn"`
	AllowedSuppliers []string          `json:"allowed_suppliers"`
	ColumnMapping    map[string]string `json:"column_mapping"`
}

// Password dibaca dari environment, tidak pernah masuk file config, git, log, atau ekspor.
func (b Branch) Password() string { return os.Getenv(b.PasswordEnv) }

type Config struct {
	Listen     string   `json:"listen"`
	SQLitePath string   `json:"sqlite_path"`
	LogPath    string   `json:"log_path"`
	MaxBatch   int      `json:"max_batch"`
	Branches   []Branch `json:"branches"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("config tidak valid: %w", err)
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8080"
	}
	if c.SQLitePath == "" {
		c.SQLitePath = "data/app.db"
	}
	if c.LogPath == "" {
		c.LogPath = "data/app.log"
	}
	if c.MaxBatch <= 0 {
		c.MaxBatch = 100
	}
	return &c, nil
}

func (c *Config) Branch(name string) (Branch, bool) {
	for _, b := range c.Branches {
		if b.Name == name {
			return b, true
		}
	}
	return Branch{}, false
}
