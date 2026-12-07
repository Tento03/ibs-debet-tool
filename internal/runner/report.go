package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"ibs-debet-tool/internal/store"

	"github.com/xuri/excelize/v2"
)

// SanitizeExcelText menetralkan sel yang diawali '=', '+', '-', '@' untuk mencegah formula injection (F-16, A9).
func SanitizeExcelText(s string) string {
	if s == "" {
		return ""
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

// ExportReportXLSX menghasilkan file laporan Excel (.xlsx) berisi ringkasan, detail baris, bermasalah, dan rekonsiliasi (F-16).
func (r *Runner) ExportReportXLSX(ctx context.Context, jobID int64) ([]byte, string, error) {
	job, err := r.store.GetJob(ctx, jobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, "", &TypedError{Type: "validation", Message: "job tidak ditemukan", Err: err}
	}
	if err != nil {
		return nil, "", &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca job: %v", err), Err: err}
	}
	rows, err := r.store.ListJobRows(ctx, jobID, "")
	if err != nil {
		return nil, "", &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca baris job: %v", err), Err: err}
	}
	rec, recErr := r.Reconcile(ctx, jobID)

	f := excelize.NewFile()
	defer func() { _ = f.Close() }()

	// Sheet 1: Ringkasan
	_ = f.SetSheetName("Sheet1", "Ringkasan")
	branchLabel := job.BranchProfile
	branchHost, branchDB := "-", "-"
	if b, ok := r.cfg.Branch(job.BranchProfile); ok {
		if b.Label != "" {
			branchLabel = b.Label
		}
		branchHost = b.Host
		branchDB = b.Database
	}

	summaryRows := [][]any{
		{"Laporan Input Massal Nota Debet IBS Sales"},
		{"Job ID", job.ID},
		{"File Sumber", SanitizeExcelText(job.FileName)},
		{"Hash File", SanitizeExcelText(job.FileHash)},
		{"Cabang / Profil", SanitizeExcelText(branchLabel)},
		{"Host / Database Target", SanitizeExcelText(branchHost + " / " + branchDB)},
		{"Operator Awal", SanitizeExcelText(job.CreatedBy)},
		{"Status Job", SanitizeExcelText(job.Status)},
		{"per_ppn Profil (%)", job.PerPPN},
		{"Baris File (Expected)", job.ExpectedRows},
		{"Total Nominal File", job.ExpectedTotal},
		{"Done", job.Counts.Done},
		{"Pending", job.Counts.Pending},
		{"Failed", job.Counts.Failed},
		{"Skipped", job.Counts.Skipped},
		{"Running", job.Counts.Running},
	}
	for i, sr := range summaryRows {
		cell := fmt.Sprintf("A%d", i+1)
		_ = f.SetSheetRow("Ringkasan", cell, &sr)
	}

	if recErr == nil && rec != nil {
		rowIdx := len(summaryRows) + 2
		_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Rekonsiliasi (F-15)"})
		rowIdx++
		_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Total Nominal Done", rec.DoneTotalAmt})
		rowIdx++
		_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Cocok File vs Done", rec.FileDoneMatch})
		rowIdx++
		_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Cek sl_dcs (Cocok / Dicek)", fmt.Sprintf("%d / %d", rec.NotesMatched, rec.NotesChecked)})
		rowIdx++
		if rec.DBCheckNote != "" {
			_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Catatan Cek DB", SanitizeExcelText(rec.DBCheckNote)})
			rowIdx++
		}
		if len(rec.SupplierChecks) > 0 {
			rowIdx++
			_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{"Supplier", "Saldo Awal", "Total DPP Terinput", "Perkiraan Akhir", "Saldo DB Sekarang", "Selisih"})
			rowIdx++
			for _, sc := range rec.SupplierChecks {
				_ = f.SetSheetRow("Ringkasan", fmt.Sprintf("A%d", rowIdx), &[]any{
					SanitizeExcelText(sc.SupID), sc.SaldoAwal, sc.DoneDPPTotal, sc.ExpectedSaldoAkhir, sc.DBSaldoSekarang, sc.Diff,
				})
				rowIdx++
			}
		}
	}

	// Sheet 2: Detail Baris
	_, _ = f.NewSheet("Detail Baris")
	headers := []any{"seq", "status", "tgl", "cha_id", "sup_id", "sub_id", "amt", "per_ppn", "dcs_id", "dpp_out", "tax_out", "err_msg", "batch_no", "operator", "remark", "updated_at"}
	_ = f.SetSheetRow("Detail Baris", "A1", &headers)

	// Sheet 3: Gagal & Dilewati
	_, _ = f.NewSheet("Gagal & Dilewati")
	_ = f.SetSheetRow("Gagal & Dilewati", "A1", &headers)

	issueRowIdx := 2
	for i, row := range rows {
		vals := []any{
			row.Seq,
			SanitizeExcelText(row.Status),
			SanitizeExcelText(row.Row.Tgl),
			SanitizeExcelText(row.ChaID),
			SanitizeExcelText(row.SupID),
			row.SubID,
			row.Amt,
			row.Row.PerPPN,
			SanitizeExcelText(row.DcsID),
			SanitizeExcelText(row.DPPOut),
			SanitizeExcelText(row.TaxOut),
			SanitizeExcelText(row.ErrMsg),
			row.BatchNo,
			SanitizeExcelText(row.Operator),
			SanitizeExcelText(row.Row.Remark),
			SanitizeExcelText(row.UpdatedAt),
		}
		_ = f.SetSheetRow("Detail Baris", fmt.Sprintf("A%d", i+2), &vals)
		if row.Status == "failed" || row.Status == "skipped" {
			_ = f.SetSheetRow("Gagal & Dilewati", fmt.Sprintf("A%d", issueRowIdx), &vals)
			issueRowIdx++
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", &TypedError{Type: "system", Message: fmt.Sprintf("gagal menulis laporan Excel: %v", err), Err: err}
	}
	fileName := fmt.Sprintf("laporan_job_%d.xlsx", jobID)
	return buf.Bytes(), fileName, nil
}
