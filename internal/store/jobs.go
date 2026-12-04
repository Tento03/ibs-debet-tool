package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ibs-debet-tool/internal/ibs"
)

var ErrNotFound = errors.New("data tidak ditemukan")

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

func (s *Store) GetJob(ctx context.Context, jobID int64) (*JobDetail, error) {
	var j JobDetail
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, file_name, file_hash, branch_profile, status, per_ppn, expected_rows, expected_total, created_by, created_at
		FROM jobs WHERE id = ?`, jobID,
	).Scan(&j.ID, &j.FileName, &j.FileHash, &j.BranchProfile, &j.Status, &j.PerPPN, &j.ExpectedRows, &j.ExpectedTotal, &j.CreatedBy, &j.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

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
