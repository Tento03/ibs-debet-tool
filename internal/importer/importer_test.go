package importer

import (
	"bytes"
	"strings"
	"testing"

	"ibs-debet-tool/internal/config"

	"github.com/xuri/excelize/v2"
)

func testBranch() config.Branch {
	return config.Branch{
		Name:             "TANGERANG",
		Label:            "Tangerang (Kaca Film)",
		Host:             "db-test",
		Database:         "ibs_test",
		DcsPrefix:        "2613",
		SubID:            8,
		PerPPN:           0,
		AllowedSuppliers: []string{"INT130100044"},
		ColumnMapping: map[string]config.ColumnNames{
			"cha_id": {"NO RANGKA"},
			"tgl":    {"TANGGAL", "TGL TRANSAKSI"},
			"sup_id": {"SUPPLIER"},
			"amt":    {"NOMINAL", "DPP"},
			"remark": {"KETERANGAN"},
		},
	}
}

func TestParseCSV_HeaderDetectionAndNormalization(t *testing.T) {
	csvData := "\xEF\xBB\xBFLAPORAN KACA FILM TANGERANG;;;\n" +
		";;;\n" +
		"NO RANGKA;TANGGAL;SUPPLIER;NOMINAL;KETERANGAN\n" +
		"MHK123456;15/01/2026;INT130100044;1.500.000;Kaca film unit 1\n" +
		"MHK654321;2026-01-16;int130100044;Rp 2,000,000.00;Kaca film unit 2\n"

	res, err := Parse("kaca_film.csv", []byte(csvData), testBranch())
	if err != nil {
		t.Fatalf("Parse gagal: %v", err)
	}
	if res.HasErrors {
		t.Fatalf("tidak diharapkan ada error, didapat: %+v", res.Issues)
	}
	if res.ExpectedRows != 2 || res.ExpectedTotal != 3500000 {
		t.Fatalf("ringkasan salah: rows=%d total=%d", res.ExpectedRows, res.ExpectedTotal)
	}
	if res.Rows[0].Tgl != "2026-01-15" || res.Rows[1].Tgl != "2026-01-16" {
		t.Fatalf("tanggal salah: %+v", res.Rows)
	}
	if res.Rows[0].SubID != 8 || res.Rows[0].SubID2 != 0 || res.Rows[0].SubID3 != 0 {
		t.Fatalf("sub_id tidak sesuai aturan profil: %+v", res.Rows[0])
	}
}

func TestParseXLSX_ExcelSerialAndInFileDuplicate(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]any{"JUDUL LAPORAN"})
	_ = f.SetSheetRow(sheet, "A3", &[]any{"NO RANGKA", "TANGGAL", "SUPPLIER", "NOMINAL"})
	_ = f.SetSheetRow(sheet, "A4", &[]any{"MHK001", 46037, "INT130100044", 1250000})
	_ = f.SetSheetRow(sheet, "A5", &[]any{"MHK001", 46038, "INT130100044", 1250000}) // duplikat F-06

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}

	res, err := Parse("data.xlsx", buf.Bytes(), testBranch())
	if err != nil {
		t.Fatalf("Parse XLSX gagal: %v", err)
	}
	if !res.HasErrors {
		t.Fatal("diharapkan mendeteksi duplikat di dalam file")
	}
	if res.Rows[0].Tgl != "2026-01-15" {
		t.Fatalf("konversi serial Excel salah: dapat %q, harap 2026-01-15", res.Rows[0].Tgl)
	}
}

func TestParseXLSX_MultiSheetAndKacaFilmAlias(t *testing.T) {
	b := testBranch()

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	_ = f.SetSheetRow("Sheet1", "A1", &[]any{"RINGKASAN KOSONG"})
	_, _ = f.NewSheet("Detail")
	_ = f.SetSheetRow("Detail", "A1", &[]any{"KACA FILM BELUM DIINPUT 1.821 UNIT BULAN SEPT-OKT"})
	_ = f.SetSheetRow("Detail", "A3", &[]any{"NO", "TGL TRANSAKSI", "SUPPLIER", "NO RANGKA", "KETERANGAN", "DPP"})
	_ = f.SetSheetRow("Detail", "A4", &[]any{1, "2026-11-02", "INT130100044 - AKSESORIS", "MHMFE74EJTK034889", "KACA FILM + KARPET Rp 125.430 / R. 034889", 113000})

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}

	res, err := Parse("kaca_film.xlsx", buf.Bytes(), b)
	if err != nil {
		t.Fatalf("Parse gagal: %v", err)
	}
	if res.HasErrors {
		t.Fatalf("tidak diharapkan error, didapat: %+v", res.Issues)
	}
	if res.Rows[0].SupID != "INT130100044" || res.Rows[0].Amt != 113000 || res.Rows[0].ChaID != "MHMFE74EJTK034889" {
		t.Fatalf("hasil normalisasi tidak sesuai: %+v", res.Rows[0])
	}
}

func TestParseCSV_InsertSlDcsFieldLimits(t *testing.T) {
	longCha := strings.Repeat("A", 21)
	longRemark := strings.Repeat("R", 256)
	csvData := "NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\n" +
		longCha + ",2026-01-15,INT130100044,113000," + longRemark + "\n"

	res, err := Parse("limits.csv", []byte(csvData), testBranch())
	if err != nil {
		t.Fatalf("Parse gagal: %v", err)
	}
	if !res.HasErrors || len(res.Issues) < 2 {
		t.Fatalf("diharapkan error panjang cha_id dan remark, didapat: %+v", res.Issues)
	}
}

func TestParseCSV_ProfileDefaultSubID2(t *testing.T) {
	b := config.Branch{
		Name:             "TANGERANG_KIRIM_UNIT",
		SubID:            7,
		SubID2:           1,
		PerPPN:           0,
		AllowedSuppliers: []string{"EXP130100025"},
		ColumnMapping: map[string]config.ColumnNames{
			"cha_id": {"NO RANGKA"},
			"tgl":    {"TGL TRANSAKSI"},
			"sup_id": {"SUPPLIER"},
			"amt":    {"Harga Kirim (DPP)"},
			"remark": {"KETERANGAN"},
		},
	}
	csvData := "NO RANGKA,TGL TRANSAKSI,SUPPLIER,Harga Kirim (DPP),KETERANGAN\n" +
		"MHMFE74EJTK032661,46343,EXP130100025 - PT. MULTI JAYA INDOTAMA,18200000,KIRIM UNIT\n"

	res, err := Parse("kirim.csv", []byte(csvData), b)
	if err != nil {
		t.Fatalf("Parse gagal: %v", err)
	}
	if res.HasErrors {
		t.Fatalf("tidak diharapkan error, didapat: %+v", res.Issues)
	}
	if res.Rows[0].SubID != 7 || res.Rows[0].SubID2 != 1 {
		t.Fatalf("sub_id/sub_id2 default profil tidak terpasang: %+v", res.Rows[0])
	}
}

func TestParseCSV_SkipsFooterWithoutNumericNoAndRequiresSubID2For203(t *testing.T) {
	b := config.Branch{
		Name:             "BBN_203",
		SubID:            203,
		AllowedSuppliers: []string{"BBN130100001"},
		ColumnMapping: map[string]config.ColumnNames{
			"cha_id": {"NO RANGKA"},
			"tgl":    {"TGL TRANSAKSI"},
			"sup_id": {"SUPPLIER"},
			"amt":    {"NOMINAL"},
			"remark": {"KETERANGAN"},
		},
	}
	csvData := "NO,NO RANGKA,TGL TRANSAKSI,SUPPLIER,NOMINAL,KETERANGAN\n" +
		"1,MHK001,2026-11-01,BBN130100001,6317000,SELISIH NOTICE\n" +
		",TOTAL,,,6317000,\n"

	res, err := Parse("bbn.csv", []byte(csvData), b)
	if err != nil {
		t.Fatalf("Parse gagal: %v", err)
	}
	if res.ExpectedRows != 1 {
		t.Fatalf("baris footer TOTAL seharusnya diabaikan, ExpectedRows=%d", res.ExpectedRows)
	}
	if !res.HasErrors {
		t.Fatal("sub_id 203 tanpa sub_id2 seharusnya menghasilkan error validasi")
	}
}
