package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadColumnAliases(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	raw := `{
		"branches": [{
			"name": "TANGERANG",
			"sub_id": 8,
			"column_mapping": {
				"cha_id": "NO RANGKA",
				"amt": ["DPP", "Harga Kirim (DPP)"]
			}
		}]
	}`
	if err := os.WriteFile(p, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := cfg.Branch("TANGERANG")
	if !ok {
		t.Fatal("cabang tidak ditemukan")
	}
	if len(b.ColumnMapping["cha_id"]) != 1 || b.ColumnMapping["cha_id"][0] != "NO RANGKA" {
		t.Fatalf("single string gagal di-unmarshal: %v", b.ColumnMapping["cha_id"])
	}
	if len(b.ColumnMapping["amt"]) != 2 || b.ColumnMapping["amt"][1] != "Harga Kirim (DPP)" {
		t.Fatalf("array alias gagal di-unmarshal: %v", b.ColumnMapping["amt"])
	}
}

func TestLoadEnvIfExists(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	content := "# komentar\r\nIBS_TEST_ENV_ONE=rahasia123\r\nIBS_TEST_ENV_TWO=\"dua=tiga\"\r\n"
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IBS_TEST_ENV_TWO", "dari_shell")
	if err := LoadEnvIfExists(p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Unsetenv("IBS_TEST_ENV_ONE") })

	if got := os.Getenv("IBS_TEST_ENV_ONE"); got != "rahasia123" {
		t.Fatalf("env dari file .env tidak terbaca: %q", got)
	}
	if got := os.Getenv("IBS_TEST_ENV_TWO"); got != "dari_shell" {
		t.Fatalf("env dari shell seharusnya tidak tertimpa: %q", got)
	}
}
