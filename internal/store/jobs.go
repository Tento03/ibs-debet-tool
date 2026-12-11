package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ibs-debet-tool/internal/ibs"
)

var (
	ErrNotFound           = errors.New("data tidak ditemukan")
	ErrJobHasExecutedRows = errors.New("job sudah memiliki baris done/running dan tidak boleh dihapus")
)

type CreateJobParams struct {
	FileName      string
	FileHash      string
	BranchProfile string
	PerPPN        float64
	ExpectedRows  int
	ExpectedTotal int64
	CreatedBy     string
}

type StatusCounts struct {
	Pending int `json:"pending"`
	Running int `json:"running"`
	Done    int `json:"done"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	Total   int `json:"total"`
}

type JobDetail struct {
	ID            int64        `json:"id"`
	FileName      string       `json:"file_name"`
	FileHash      string       `json:"file_hash"`
	BranchProfile string       `json:"branch_profile"`
	Status        string       `json:"status"`
	PerPPN        float64      `json:"per_ppn"`
	ExpectedRows  int          `json:"expected_rows"`
	ExpectedTotal int64        `json:"expected_total"`
	SaldoAwalJSON string       `json:"saldo_awal_json,omitempty"`
	NextBatchNo   int          `json:"next_batch_no"`
	CreatedBy     string       `json:"created_by"`
	CreatedAt     string       `json:"created_at"`
	Counts        StatusCounts `json:"counts"`
}

type JobRow struct {
	ID        int64   `json:"id"`
	JobID     int64   `json:"job_id"`
	Seq       int     `json:"seq"`
	ChaID     string  `json:"cha_id"`
	SupID     string  `json:"sup_id"`
	SubID     int     `json:"sub_id"`
	Amt       int64   `json:"amt"`
	Row       ibs.Row `json:"row"`
	Status    string  `json:"status"`
	DcsID     string  `json:"dcs_id,omitempty"`
	DPPOut    string  `json:"dpp_out,omitempty"`
	TaxOut    string  `json:"tax_out,omitempty"`
	ErrMsg    string  `json:"err_msg,omitempty"`
	BatchNo   int     `json:"batch_no,omitempty"`
	Operator  string  `json:"operator,omitempty"`
	UpdatedAt string  `json:"updated_at"`
}

func (s *Store) FindJobsByFileHash(ctx context.Context, fileHash string) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM jobs WHERE file_hash = ? ORDER BY id DESC`, fileHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) CreatePreviewJob(ctx context.Context, p CreateJobParams, rows []ibs.Row) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO jobs(file_name, file_hash, branch_profile, status, per_ppn, expected_rows, expected_total, created_by)
		VALUES(?, ?, ?, 'previewed', ?, ?, ?, ?)`,
		p.FileName, p.FileHash, p.BranchProfile, p.PerPPN, p.ExpectedRows, p.ExpectedTotal, p.CreatedBy,
	)
	if err != nil {
		return 0, fmt.Errorf("simpan job: %w", err)
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO job_rows(job_id, seq, cha_id, sup_id, sub_id, amt, canonical_json, status)
		VALUES(?, ?, ?, ?, ?, ?, ?, 'pending')`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			return 0, err
		}
		if _, err := stmt.ExecContext(ctx, jobID, r.Seq, r.ChaID, r.SupID, r.SubID, r.Amt, string(raw)); err != nil {
			return 0, fmt.Errorf("simpan baris seq %d: %w", r.Seq, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return jobID, nil
}

func (s *Store) ListJobs(ctx context.Context, limit int) ([]JobDetail, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id FROM jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	out := make([]JobDetail, 0, len(ids))
	for _, id := range ids {
		j, err := s.GetJob(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, nil
}

func (s *Store) GetJob(ctx context.Context, jobID int64) (*JobDetail, error) {
	var j JobDetail
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, file_name, file_hash, branch_profile, status, per_ppn, expected_rows, expected_total,
		       COALESCE(saldo_awal_json, ''), created_by, created_at
		FROM jobs WHERE id = ?`, jobID,
	).Scan(&j.ID, &j.FileName, &j.FileHash, &j.BranchProfile, &j.Status, &j.PerPPN, &j.ExpectedRows, &j.ExpectedTotal, &j.SaldoAwalJSON, &j.CreatedBy, &j.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	var maxBatch int
	if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(batch_no), 0) FROM job_rows WHERE job_id = ?`, jobID).Scan(&maxBatch); err != nil {
		return nil, err
	}
	j.NextBatchNo = maxBatch + 1

	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM job_rows WHERE job_id = ? GROUP BY status`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var status string
		var cnt int
		if err := rows.Scan(&status, &cnt); err != nil {
			return nil, err
		}
		switch status {
		case "pending":
			j.Counts.Pending = cnt
		case "running":
			j.Counts.Running = cnt
		case "done":
			j.Counts.Done = cnt
		case "failed":
			j.Counts.Failed = cnt
		case "skipped":
			j.Counts.Skipped = cnt
		}
		j.Counts.Total += cnt
	}
	return &j, rows.Err()
}

func (s *Store) ListJobRows(ctx context.Context, jobID int64, status string) ([]JobRow, error) {
	query := `
		SELECT id, job_id, seq, cha_id, sup_id, sub_id, amt, canonical_json, status,
		       COALESCE(dcs_id,''), COALESCE(dpp_out,''), COALESCE(tax_out,''),
		       COALESCE(err_msg,''), COALESCE(batch_no,0), COALESCE(operator,''), updated_at
		FROM job_rows WHERE job_id = ?`
	args := []any{jobID}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY seq ASC`

	return s.scanJobRows(ctx, query, args...)
}

func (s *Store) ListNextPendingRows(ctx context.Context, jobID int64, limit int) ([]JobRow, error) {
	return s.scanJobRows(ctx, `
		SELECT id, job_id, seq, cha_id, sup_id, sub_id, amt, canonical_json, status,
		       COALESCE(dcs_id,''), COALESCE(dpp_out,''), COALESCE(tax_out,''),
		       COALESCE(err_msg,''), COALESCE(batch_no,0), COALESCE(operator,''), updated_at
		FROM job_rows WHERE job_id = ? AND status = 'pending' ORDER BY seq ASC LIMIT ?`,
		jobID, limit,
	)
}

func (s *Store) scanJobRows(ctx context.Context, query string, args ...any) ([]JobRow, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []JobRow{}
	for rows.Next() {
		var r JobRow
		var canonical string
		if err := rows.Scan(
			&r.ID, &r.JobID, &r.Seq, &r.ChaID, &r.SupID, &r.SubID, &r.Amt, &canonical, &r.Status,
			&r.DcsID, &r.DPPOut, &r.TaxOut, &r.ErrMsg, &r.BatchNo, &r.Operator, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(canonical), &r.Row)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListJobDistinctSuppliers(ctx context.Context, jobID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT sup_id FROM job_rows WHERE job_id = ? ORDER BY sup_id ASC`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sup string
		if err := rows.Scan(&sup); err != nil {
			return nil, err
		}
		if sup != "" {
			out = append(out, sup)
		}
	}
	return out, rows.Err()
}

func (s *Store) SetJobSaldoAwalIfEmpty(ctx context.Context, jobID int64, saldoJSON string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs
		SET saldo_awal_json = CASE WHEN COALESCE(saldo_awal_json, '') = '' THEN ? ELSE saldo_awal_json END,
		    status = CASE WHEN status = 'previewed' THEN 'running' ELSE status END
		WHERE id = ?`,
		saldoJSON, jobID,
	)
	return err
}

func (s *Store) MarkRowRunning(ctx context.Context, rowID int64, batchNo int, operator string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE job_rows
		SET status = 'running', batch_no = ?, operator = ?, err_msg = '', updated_at = datetime('now')
		WHERE id = ?`,
		batchNo, operator, rowID,
	)
	return err
}

func (s *Store) MarkRowDone(ctx context.Context, rowID int64, res ibs.Result) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE job_rows
		SET status = 'done', dcs_id = ?, dpp_out = ?, tax_out = ?, err_msg = '', updated_at = datetime('now')
		WHERE id = ?`,
		res.DcsID, res.DPP, res.Tax, rowID,
	)
	return err
}

func (s *Store) MarkRowFailed(ctx context.Context, rowID int64, errMsg string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE job_rows
		SET status = 'failed', err_msg = ?, updated_at = datetime('now')
		WHERE id = ?`,
		errMsg, rowID,
	)
	return err
}

func (s *Store) MarkRowSkipped(ctx context.Context, rowID int64, dcsID, reason string, batchNo int, operator string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE job_rows
		SET status = 'skipped', dcs_id = ?, err_msg = ?, batch_no = ?, operator = ?, updated_at = datetime('now')
		WHERE id = ?`,
		dcsID, reason, batchNo, operator, rowID,
	)
	return err
}

func (s *Store) ResetRowPending(ctx context.Context, rowID int64) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE job_rows
		SET status = 'pending', err_msg = '', updated_at = datetime('now')
		WHERE id = ?`,
		rowID,
	)
	return err
}

func (s *Store) RefreshJobStatus(ctx context.Context, jobID int64) (string, error) {
	j, err := s.GetJob(ctx, jobID)
	if err != nil {
		return "", err
	}
	nextStatus := "running"
	if j.Counts.Pending == 0 && j.Counts.Running == 0 {
		nextStatus = "done"
	} else if j.Counts.Done == 0 && j.Counts.Failed == 0 && j.Counts.Skipped == 0 && j.Counts.Running == 0 {
		nextStatus = "previewed"
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status = ? WHERE id = ?`, nextStatus, jobID); err != nil {
		return "", err
	}
	return nextStatus, nil
}

// DeleteUnstartedJob menghapus job dari SQLite hanya bila belum ada baris done atau running.
func (s *Store) DeleteUnstartedJob(ctx context.Context, jobID int64) (*JobDetail, error) {
	j, err := s.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if j.Counts.Done > 0 || j.Counts.Running > 0 {
		return nil, ErrJobHasExecutedRows
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM job_rows WHERE job_id = ?`, jobID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, jobID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return j, nil
}
