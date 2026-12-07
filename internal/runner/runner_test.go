package runner

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/ibs"
	"ibs-debet-tool/internal/store"

	"github.com/xuri/excelize/v2"
)

func setupRunnerTest(t *testing.T, fake *ibs.Fake, prefix string) (*Runner, *store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := &config.Config{
		MaxBatch: 100,
		Branches: []config.Branch{{
			Name:             "TANGERANG",
			Label:            "Tangerang (Kaca Film)",
			Host:             "db-copy",
			Database:         "ibs_copy",
			DcsPrefix:        prefix,
			SubID:            8,
			PerPPN:           0,
			AllowedSuppliers: []string{"INT130100044"},
		}},
	}

	rows := []ibs.Row{
		{Seq: 1, Tgl: "2026-01-15", SupID: "INT130100044", SubID: 8, ChaID: "MHK001", Amt: 113000, PerPPN: 0, Remark: "=SUM(1,2)"},
		{Seq: 2, Tgl: "2026-01-16", SupID: "INT130100044", SubID: 8, ChaID: "MHK002", Amt: 113000, PerPPN: 0, Remark: "+cmd"},
		{Seq: 3, Tgl: "2026-01-17", SupID: "INT130100044", SubID: 8, ChaID: "MHK003", Amt: 113000, PerPPN: 0, Remark: "-1+1"},
	}
	jobID, err := st.CreatePreviewJob(context.Background(), store.CreateJobParams{
		FileName:      "kf.xlsx",
		FileHash:      "hash123",
		BranchProfile: "TANGERANG",
		PerPPN:        0,
		ExpectedRows:  3,
		ExpectedTotal: 339000,
		CreatedBy:     "tento",
	}, rows)
	if err != nil {
		t.Fatal(err)
	}

	r := New(cfg, st, func(config.Branch) (ibs.Adapter, error) { return fake, nil })
	return r, st, jobID
}

// A1, A2, A8: eksekusi selesai, rekonsiliasi saldo cocok, dcs_id tercatat.
func TestRunBatchAndReconcile_Success(t *testing.T) {
	fake := ibs.NewFake()
	fake.SupplierBuy["INT130100044"] = 500000
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	res1, err := r.RunBatch(context.Background(), jobID, 2, "budi")
	if err != nil {
		t.Fatalf("batch 1 gagal: %v", err)
	}
	if res1.OkN != 2 || res1.Job.Counts.Pending != 1 || res1.Outcomes[0].DcsID == "" {
		t.Fatalf("hasil batch 1 salah: %+v", res1)
	}

	res2, err := r.RunBatch(context.Background(), jobID, 2, "budi")
	if err != nil {
		t.Fatalf("batch 2 gagal: %v", err)
	}
	if res2.OkN != 1 || res2.Job.Status != "done" || res2.Job.Counts.Done != 3 {
		t.Fatalf("hasil batch 2 salah: %+v", res2)
	}

	rec, err := r.Reconcile(context.Background(), jobID)
	if err != nil {
		t.Fatalf("Reconcile gagal: %v", err)
	}
	if !rec.FileDoneMatch || rec.NotesMatched != 3 || len(rec.NoteMismatches) != 0 {
		t.Fatalf("rekonsiliasi tidak cocok: %+v", rec)
	}
	if len(rec.SupplierChecks) != 1 || rec.SupplierChecks[0].SaldoAwal != 500000 || rec.SupplierChecks[0].DBSaldoSekarang != 839000 || rec.SupplierChecks[0].Diff != 0 {
		t.Fatalf("saldo supplier tidak cocok: %+v", rec.SupplierChecks)
	}
	if len(rec.CarChecks) != 3 || rec.CarChecks[0].DBAmtOthers != 113000 || rec.CarChecks[0].Diff != 0 {
		t.Fatalf("saldo ms_sl_car tidak cocok: %+v", rec.CarChecks)
	}
}

// A3: nota sudah ada di sl_dcs -> skipped tanpa menulis ulang.
func TestRunBatch_DuplicateSkipped(t *testing.T) {
	fake := ibs.NewFake()
	fake.Notes[ibs.Key{ChaID: "MHK002", SupID: "INT130100044", SubID: 8, Amt: 113000}] = []string{"2613999999"}
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	res, err := r.RunBatch(context.Background(), jobID, 3, "budi")
	if err != nil {
		t.Fatalf("RunBatch gagal: %v", err)
	}
	if res.OkN != 2 || res.SkippedN != 1 || fake.Next != 3 {
		t.Fatalf("seharusnya 2 ok & 1 skipped, didapat: %+v (fake.Next=%d)", res, fake.Next)
	}
}

// A4: koneksi putus / baris running tertinggal -> batch berikutnya cek sl_dcs & pulihkan tanpa ganda.
func TestRunBatch_RecoverStuckRunning(t *testing.T) {
	fake := ibs.NewFake()
	fake.DropConnOnSeq = 2
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	res1, err := r.RunBatch(context.Background(), jobID, 3, "budi")
	if err != nil {
		t.Fatalf("RunBatch seharusnya mengembalikan hasil parsial, bukan err: %v", err)
	}
	if !res1.StoppedOnError || res1.StopErrorType != "system" || res1.OkN != 1 || res1.Job.Counts.Running != 1 {
		t.Fatalf("status saat koneksi putus salah: %+v", res1)
	}

	// Simulasikan nota seq 2 sebenarnya sempat masuk ke sl_dcs sebelum koneksi putus.
	fake.DropConnOnSeq = 0
	fake.Notes[ibs.Key{ChaID: "MHK002", SupID: "INT130100044", SubID: 8, Amt: 113000}] = []string{"2613000099"}
	fake.NoteDetails["2613000099"] = ibs.NoteRecord{DcsID: "2613000099", ChaID: "MHK002", SupID: "INT130100044", SubID: 8, Amt: 113000}

	res2, err := r.RunBatch(context.Background(), jobID, 3, "budi")
	if err != nil {
		t.Fatalf("batch lanjutan gagal: %v", err)
	}
	if res2.OkN != 1 || res2.Job.Counts.Done != 3 || res2.Job.Counts.Running != 0 {
		t.Fatalf("pemulihan baris running salah: %+v", res2)
	}
}

// A5: error prosedur berhenti di baris tersebut; sebelumnya done, sesudahnya pending.
func TestRunBatch_StopsAtFirstProcedureError(t *testing.T) {
	fake := ibs.NewFake()
	fake.FailOn[2] = "Unit tidak bisa input karena sudah DO dibulan yang berbeda"
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	res, err := r.RunBatch(context.Background(), jobID, 3, "budi")
	if err != nil {
		t.Fatalf("RunBatch gagal: %v", err)
	}
	if !res.StoppedOnError || res.StopErrorType != "procedure" || res.OkN != 1 || res.FailedN != 1 {
		t.Fatalf("stop behavior salah: %+v", res)
	}
	if res.Job.Counts.Done != 1 || res.Job.Counts.Failed != 1 || res.Job.Counts.Pending != 1 {
		t.Fatalf("hitungan status pasca gagal salah: %+v", res.Job.Counts)
	}
}

// A6: cabang sedang dikunci -> ditolak.
func TestRunBatch_ConcurrentBranchLockRejected(t *testing.T) {
	fake := ibs.NewFake()
	fake.Locked["ibs_debet_TANGERANG"] = true
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	_, err := r.RunBatch(context.Background(), jobID, 1, "budi")
	if err == nil {
		t.Fatal("diharapkan ditolak karena cabang sedang terkunci")
	}
}

// A7: prefix dcs_id tidak cocok profil -> ditolak sebelum baris pertama.
func TestRunBatch_WrongPrefixRejected(t *testing.T) {
	fake := ibs.NewFake()
	fake.Profile = ibs.ProfileInfo{Host: "db-copy", Database: "ibs_copy", NextDcsID: "9999000001"}
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	_, err := r.RunBatch(context.Background(), jobID, 1, "budi")
	if !errors.Is(err, ErrProfileMismatch) {
		t.Fatalf("diharapkan ErrProfileMismatch, didapat: %v", err)
	}
	if fake.Next != 1 {
		t.Fatalf("tidak boleh menulis baris pertama saat prefix salah, fake.Next=%d", fake.Next)
	}
}

// A9: ekspor Excel menetralkan sel berawalan =, +, -, @.
func TestExportReportXLSX_FormulaSanitization(t *testing.T) {
	fake := ibs.NewFake()
	r, _, jobID := setupRunnerTest(t, fake, "2613")

	data, name, err := r.ExportReportXLSX(context.Background(), jobID)
	if err != nil {
		t.Fatalf("ExportReportXLSX gagal: %v", err)
	}
	if name != "laporan_job_1.xlsx" {
		t.Fatalf("nama file salah: %q", name)
	}

	xf, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = xf.Close() }()

	// Kolom O (remark) baris 2, 3, 4: '=SUM(1,2), '+cmd, '-1+1
	c1, _ := xf.GetCellValue("Detail Baris", "O2")
	c2, _ := xf.GetCellValue("Detail Baris", "O3")
	c3, _ := xf.GetCellValue("Detail Baris", "O4")
	if c1 != "'=SUM(1,2)" || c2 != "'+cmd" || c3 != "'-1+1" {
		t.Fatalf("netralisasi formula gagal: %q %q %q", c1, c2, c3)
	}
	if SanitizeExcelText("@ADMIN") != "'@ADMIN" {
		t.Fatal("awalan @ tidak dinetralkan")
	}
}
