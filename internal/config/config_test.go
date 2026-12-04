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
