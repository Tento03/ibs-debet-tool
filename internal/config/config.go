package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ColumnNames menerima satu nama kolom ("DPP") atau daftar alias (["DPP", "Harga Kirim (DPP)"]) di JSON.
type ColumnNames []string

func (c *ColumnNames) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if single != "" {
			*c = ColumnNames{single}
		} else {
			*c = nil
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("column_mapping harus berupa string atau array string: %w", err)
	}
	*c = ColumnNames(list)
	return nil
}

// Branch mendefinisikan profil cabang + jenis nota sesuai PRD v0.2 bagian 7.
type Branch struct {
	Name             string                 `json:"name"`
	Label            string                 `json:"label"`
	Host             string                 `json:"host"`
	Port             int                    `json:"port"`
	Database         string                 `json:"database"`
	User             string                 `json:"user"`
	PasswordEnv      string                 `json:"password_env"`
	DcsPrefix        string                 `json:"dcs_prefix"`
	SubID            int                    `json:"sub_id"`
	SubID2           int                    `json:"sub_id2,omitempty"`
	PerPPN           float64                `json:"per_ppn"`
	AllowedSuppliers []string               `json:"allowed_suppliers"`
	ColumnMapping    map[string]ColumnNames `json:"column_mapping"`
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

// LoadEnvIfExists membaca file .env sederhana (KEY=VALUE) tanpa menimpa env yang sudah diset di shell.
func LoadEnvIfExists(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return err
			}
		}
	}
	return nil
}
