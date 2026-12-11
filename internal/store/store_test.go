package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"ibs-debet-tool/internal/ibs"
)

func TestOpenSchemaTwoTables(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "nested", "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	rows, err := s.DB.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if len(tables) != 2 || tables[0] != "job_rows" || tables[1] != "jobs" {
		t.Fatalf("diharapkan hanya tabel [job_rows jobs], didapat %v", tables)
	}
}

func TestCreatePreviewJobAndQuery(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	rows := []ibs.Row{
		{Seq: 1, Tgl: "2026-01-15", SupID: "INT130100044", SubID: 8, ChaID: "MHK001", Amt: 1500000, PerPPN: 0},
		{Seq: 2, Tgl: "2026-01-16", SupID: "INT130100044", SubID: 8, ChaID: "MHK002", Amt: 2000000, PerPPN: 0},
	}
	id, err := s.CreatePreviewJob(ctx, CreateJobParams{
		FileName:      "test.csv",
		FileHash:      "abc123",
		BranchProfile: "TANGERANG",
		PerPPN:        0,
		ExpectedRows:  2,
		ExpectedTotal: 3500000,
		CreatedBy:     "budi",
	}, rows)
	if err != nil {
		t.Fatalf("CreatePreviewJob gagal: %v", err)
	}

	job, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatalf("GetJob gagal: %v", err)
	}
	if job.Status != "previewed" || job.Counts.Pending != 2 || job.Counts.Total != 2 {
		t.Fatalf("status/hitungan job salah: %+v", job)
	}

	gotRows, err := s.ListJobRows(ctx, id, "pending")
	if err != nil {
		t.Fatalf("ListJobRows gagal: %v", err)
	}
	if len(gotRows) != 2 || gotRows[0].ChaID != "MHK001" {
		t.Fatalf("isi rows salah: %+v", gotRows)
	}

	hashes, err := s.FindJobsByFileHash(ctx, "abc123")
	if err != nil || len(hashes) != 1 || hashes[0] != id {
		t.Fatalf("FindJobsByFileHash salah: %v, %v", hashes, err)
	}

	if err := s.SetJobSaldoAwalIfEmpty(ctx, id, `{"INT130100044":1000}`); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRowRunning(ctx, gotRows[0].ID, 1, "budi"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRowDone(ctx, gotRows[0].ID, ibs.Result{DcsID: "2613000001", DPP: "1500000", Tax: "0"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRowSkipped(ctx, gotRows[1].ID, "2613000002", "sudah ada", 1, "budi"); err != nil {
		t.Fatal(err)
	}
	status, err := s.RefreshJobStatus(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if status != "done" {
		t.Fatalf("status job diharapkan done, didapat %q", status)
	}
}

func TestDeleteUnstartedJobGuard(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	rows := []ibs.Row{{Seq: 1, Tgl: "2026-01-15", SupID: "INT130100044", SubID: 8, ChaID: "MHK001", Amt: 113000}}
	id1, err := s.CreatePreviewJob(ctx, CreateJobParams{FileName: "a.csv", FileHash: "h1", BranchProfile: "TANGERANG", ExpectedRows: 1, ExpectedTotal: 113000, CreatedBy: "tento"}, rows)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteUnstartedJob(ctx, id1); err != nil {
		t.Fatalf("job previewed seharusnya boleh dihapus: %v", err)
	}
	if _, err := s.GetJob(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("job seharusnya sudah terhapus, didapat: %v", err)
	}

	id2, err := s.CreatePreviewJob(ctx, CreateJobParams{FileName: "b.csv", FileHash: "h2", BranchProfile: "TANGERANG", ExpectedRows: 1, ExpectedTotal: 113000, CreatedBy: "tento"}, rows)
	if err != nil {
		t.Fatal(err)
	}
	gotRows, _ := s.ListJobRows(ctx, id2, "")
	_ = s.MarkRowDone(ctx, gotRows[0].ID, ibs.Result{DcsID: "DC-2613000001"})
	if _, err := s.DeleteUnstartedJob(ctx, id2); !errors.Is(err, ErrJobHasExecutedRows) {
		t.Fatalf("job dengan baris done harus ditolak, didapat: %v", err)
	}
}
