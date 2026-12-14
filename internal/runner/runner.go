package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/ibs"
	"ibs-debet-tool/internal/store"
)

var (
	ErrBranchBusy      = errors.New("cabang sedang menjalankan batch lain")
	ErrProfileMismatch = errors.New("profil cabang tidak cocok dengan database tujuan")
)

type TypedError struct {
	Type    string // "validation" | "procedure" | "system"
	Message string
	Err     error
}

func (e *TypedError) Error() string { return e.Message }
func (e *TypedError) Unwrap() error { return e.Err }

type AdapterFactory func(config.Branch) (ibs.Adapter, error)

type Runner struct {
	cfg        *config.Config
	store      *store.Store
	newAdapter AdapterFactory

	mu          sync.Mutex
	branchLocks map[string]*sync.Mutex

	progress sync.Map
}

func New(cfg *config.Config, st *store.Store, factory AdapterFactory) *Runner {
	if factory == nil {
		factory = func(b config.Branch) (ibs.Adapter, error) {
			return ibs.Open(b)
		}
	}
	return &Runner{
		cfg:         cfg,
		store:       st,
		newAdapter:  factory,
		branchLocks: map[string]*sync.Mutex{},
	}
}

func (r *Runner) branchMutex(branchName string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.branchLocks[branchName]
	if !ok {
		m = &sync.Mutex{}
		r.branchLocks[branchName] = m
	}
	return m
}

type BatchRowOutcome struct {
	Seq    int    `json:"seq"`
	ChaID  string `json:"cha_id"`
	Amt    int64  `json:"amt"`
	Status string `json:"status"`
	DcsID  string `json:"dcs_id,omitempty"`
	DPPOut string `json:"dpp_out,omitempty"`
	TaxOut string `json:"tax_out,omitempty"`
	ErrMsg string `json:"err_msg,omitempty"`
}

type RunResult struct {
	JobID          int64             `json:"job_id"`
	BatchNo        int               `json:"batch_no"`
	RequestedN     int               `json:"requested_n"`
	ExecutedN      int               `json:"executed_n"`
	OkN            int               `json:"ok_n"`
	SkippedN       int               `json:"skipped_n"`
	FailedN        int               `json:"failed_n"`
	StoppedOnError bool              `json:"stopped_on_error"`
	StopReason     string            `json:"stop_reason,omitempty"`
	StopErrorType  string            `json:"stop_error_type,omitempty"`
	Outcomes       []BatchRowOutcome `json:"outcomes"`
	Job            *store.JobDetail  `json:"job"`
}

func (r *Runner) Progress(jobID int64) Progress {
	if v, ok := r.progress.Load(jobID); ok {
		return v.(Progress)
	}
	return Progress{}
}

// RunBatch mengeksekusi n baris pending berikutnya secara sinkron (F-07..F-14).
func (r *Runner) RunBatch(ctx context.Context, jobID int64, n int, operator string) (*RunResult, error) {
	if n <= 0 {
		return nil, &TypedError{Type: "validation", Message: "jumlah baris (n) minimal 1"}
	}
	if r.cfg.MaxBatch > 0 && n > r.cfg.MaxBatch {
		return nil, &TypedError{Type: "validation", Message: fmt.Sprintf("jumlah baris (n=%d) melebihi batas max_batch (%d)", n, r.cfg.MaxBatch)}
	}

	job, err := r.store.GetJob(ctx, jobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, &TypedError{Type: "validation", Message: "job tidak ditemukan", Err: err}
	}
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca job: %v", err), Err: err}
	}

	operator = strings.TrimSpace(operator)
	if operator == "" {
		operator = job.CreatedBy
	}
	if operator == "" {
		return nil, &TypedError{Type: "validation", Message: "nama operator wajib diisi"}
	}
	if utf8.RuneCountInString(operator) > 10 {
		return nil, &TypedError{Type: "validation", Message: "nama operator maksimal 10 karakter (F-14)"}
	}

	branch, ok := r.cfg.Branch(job.BranchProfile)
	if !ok {
		return nil, &TypedError{Type: "validation", Message: fmt.Sprintf("profil cabang %q tidak ditemukan di config", job.BranchProfile)}
	}
	if branch.Host == "" || branch.Host == "ISI_HOST" || branch.Database == "" || branch.Database == "ISI_NAMA_DATABASE" {
		return nil, &TypedError{Type: "validation", Message: "host/database profil cabang belum dikonfigurasi"}
	}

	// F-09: satu job aktif per cabang (mutex proses).
	bMu := r.branchMutex(branch.Name)
	if !bMu.TryLock() {
		return nil, &TypedError{Type: "validation", Message: fmt.Sprintf("cabang %s sedang menjalankan batch lain", branch.Name), Err: ErrBranchBusy}
	}
	defer bMu.Unlock()

	adapter, err := r.newAdapter(branch)
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membuka koneksi ke DB IBS: %v", err), Err: err}
	}
	defer func() { _ = adapter.Close() }()

	// F-09: kunci level database MySQL (GET_LOCK) pada koneksi yang sama.
	releaseLock, err := adapter.AcquireLock(ctx, "ibs_debet_"+branch.Name)
	if err != nil {
		return nil, &TypedError{Type: "validation", Message: err.Error(), Err: err}
	}
	defer func() { _ = releaseLock() }()

	// F-10: cocokkan profil cabang sebelum baris pertama.
	info, err := adapter.CheckProfile(ctx)
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal memeriksa profil DB IBS: %v", err), Err: err}
	}
	if err := VerifyProfileInfo(branch, info); err != nil {
		return nil, &TypedError{Type: "validation", Message: err.Error(), Err: ErrProfileMismatch}
	}

	// F-13 / A4: pulihkan baris `running` yang tertinggal bila proses sebelumnya terputus.
	if err := r.recoverStuckRunningRows(ctx, adapter, jobID); err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal memulihkan baris running: %v", err), Err: err}
	}

	// F-15: simpan saldo awal ms_sup.amt_buy sekali sebelum baris pertama dieksekusi.
	if job.SaldoAwalJSON == "" {
		if err := r.captureInitialBalances(ctx, adapter, jobID); err != nil {
			return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal mengambil saldo awal ms_sup: %v", err), Err: err}
		}
	}

	pendingRows, err := r.store.ListNextPendingRows(ctx, jobID, n)
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca baris pending: %v", err), Err: err}
	}

	batchNo := job.NextBatchNo
	out := &RunResult{
		JobID:      jobID,
		BatchNo:    batchNo,
		RequestedN: n,
		Outcomes:   make([]BatchRowOutcome, 0, len(pendingRows)),
	}

	defer r.progress.Delete(jobID)
	for i, row := range pendingRows {
		r.progress.Store(jobID, Progress{Running: true, Done: i, Total: len(pendingRows)})
		out.ExecutedN++

		// F-08: cek ulang ke sl_dcs sebelum menulis.
		existing, err := adapter.FindByKey(ctx, row.Row.Key())
		if err != nil {
			out.StoppedOnError = true
			out.StopErrorType = "system"
			out.StopReason = fmt.Sprintf("gagal cek duplikat sl_dcs di seq %d: %v", row.Seq, err)
			break
		}
		if len(existing) > 0 {
			reason := fmt.Sprintf("sudah ada di sl_dcs (%s)", strings.Join(existing, ", "))
			if err := r.store.MarkRowSkipped(ctx, row.ID, existing[0], reason, batchNo, operator); err != nil {
				out.StoppedOnError = true
				out.StopErrorType = "system"
				out.StopReason = fmt.Sprintf("gagal simpan status skipped: %v", err)
				break
			}
			out.SkippedN++
			out.Outcomes = append(out.Outcomes, BatchRowOutcome{
				Seq: row.Seq, ChaID: row.ChaID, Amt: row.Amt,
				Status: "skipped", DcsID: existing[0], ErrMsg: reason,
			})
			continue
		}

		// F-11: tandai running lalu panggil InsertSlDcs.
		if err := r.store.MarkRowRunning(ctx, row.ID, batchNo, operator); err != nil {
			out.StoppedOnError = true
			out.StopErrorType = "system"
			out.StopReason = fmt.Sprintf("gagal update status running di seq %d: %v", row.Seq, err)
			break
		}

		res, err := adapter.InsertSlDcs(ctx, row.Row, operator)
		if err != nil {
			// Error sistem: biarkan running agar batch berikutnya mengecek sl_dcs (F-13).
			out.StoppedOnError = true
			out.StopErrorType = "system"
			out.StopReason = fmt.Sprintf("error koneksi/sistem pada seq %d: %v", row.Seq, err)
			out.Outcomes = append(out.Outcomes, BatchRowOutcome{
				Seq: row.Seq, ChaID: row.ChaID, Amt: row.Amt,
				Status: "running", ErrMsg: err.Error(),
			})
			break
		}

		if res.CErr != "" {
			if err := r.store.MarkRowFailed(ctx, row.ID, res.CErr); err != nil {
				out.StoppedOnError = true
				out.StopErrorType = "system"
				out.StopReason = fmt.Sprintf("gagal simpan status failed di seq %d: %v", row.Seq, err)
				break
			}
			out.FailedN++
			out.StoppedOnError = true
			out.StopErrorType = "procedure"
			out.StopReason = res.CErr
			out.Outcomes = append(out.Outcomes, BatchRowOutcome{
				Seq: row.Seq, ChaID: row.ChaID, Amt: row.Amt,
				Status: "failed", ErrMsg: res.CErr,
			})
			// F-12: berhenti di error pertama.
			break
		}

		if err := r.store.MarkRowDone(ctx, row.ID, res); err != nil {
			out.StoppedOnError = true
			out.StopErrorType = "system"
			out.StopReason = fmt.Sprintf("nota %s terinput tetapi gagal simpan ke SQLite di seq %d: %v", res.DcsID, row.Seq, err)
			break
		}
		out.OkN++
		out.Outcomes = append(out.Outcomes, BatchRowOutcome{
			Seq: row.Seq, ChaID: row.ChaID, Amt: row.Amt,
			Status: "done", DcsID: res.DcsID, DPPOut: res.DPP, TaxOut: res.Tax,
		})
	}

	if _, err := r.store.RefreshJobStatus(ctx, jobID); err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal memperbarui status job: %v", err), Err: err}
	}
	updatedJob, err := r.store.GetJob(ctx, jobID)
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca ringkasan job: %v", err), Err: err}
	}
	out.Job = updatedJob
	return out, nil
}

// VerifyProfileInfo mencocokkan database, hostname (jika non-IP), dan prefix calon dcs_id terhadap profil cabang (F-10).
func VerifyProfileInfo(branch config.Branch, info ibs.ProfileInfo) error {
	if branch.Database != "" && !strings.EqualFold(strings.TrimSpace(info.Database), strings.TrimSpace(branch.Database)) {
		return fmt.Errorf("nama database DB (%q) tidak cocok dengan profil %s (%q)", info.Database, branch.Name, branch.Database)
	}
	// Jika branch.Host berupa hostname (bukan alamat IP), pastikan cocok dengan @@hostname.
	if branch.Host != "" && net.ParseIP(branch.Host) == nil && info.Host != "" {
		cfgHost := strings.ToLower(strings.TrimSpace(branch.Host))
		dbHost := strings.ToLower(strings.TrimSpace(info.Host))
		if dbHost != cfgHost && !strings.HasPrefix(cfgHost, dbHost+".") {
			return fmt.Errorf("hostname DB (%q) tidak cocok dengan profil %s (%q)", info.Host, branch.Name, branch.Host)
		}
	}
	if branch.DcsPrefix != "" && info.NextDcsID != "" && !strings.HasPrefix(info.NextDcsID, branch.DcsPrefix) {
		return fmt.Errorf("prefix dcs_id (%q dari %q) tidak cocok dengan profil %s (%q)", info.NextDcsID, info.Database, branch.Name, branch.DcsPrefix)
	}
	return nil
}

func (r *Runner) recoverStuckRunningRows(ctx context.Context, adapter ibs.Adapter, jobID int64) error {
	stuck, err := r.store.ListJobRows(ctx, jobID, "running")
	if err != nil {
		return err
	}
	for _, row := range stuck {
		existing, err := adapter.FindByKey(ctx, row.Row.Key())
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			if err := r.store.MarkRowDone(ctx, row.ID, ibs.Result{DcsID: existing[0]}); err != nil {
				return err
			}
		} else {
			if err := r.store.ResetRowPending(ctx, row.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Runner) captureInitialBalances(ctx context.Context, adapter ibs.Adapter, jobID int64) error {
	suppliers, err := r.store.ListJobDistinctSuppliers(ctx, jobID)
	if err != nil {
		return err
	}
	balances := make(map[string]float64, len(suppliers))
	for _, supID := range suppliers {
		bal, err := adapter.GetSupplierBuyTotal(ctx, supID)
		if err != nil {
			return fmt.Errorf("supplier %s: %w", supID, err)
		}
		balances[supID] = bal
	}
	raw, err := json.Marshal(balances)
	if err != nil {
		return err
	}
	return r.store.SetJobSaldoAwalIfEmpty(ctx, jobID, string(raw))
}

type NoteMismatch struct {
	Seq    int    `json:"seq"`
	DcsID  string `json:"dcs_id"`
	Reason string `json:"reason"`
}

type CarBalanceCheck struct {
	ChaID       string  `json:"cha_id"`
	NoteCount   int     `json:"note_count"`
	ExpectedDPP float64 `json:"expected_dpp"`
	DBAmtOthers float64 `json:"db_amt_others"`
	FoundInDB   bool    `json:"found_in_db"`
	Diff        float64 `json:"diff"`
}

type SupplierBalanceCheck struct {
	SupID              string  `json:"sup_id"`
	SaldoAwal          float64 `json:"saldo_awal"`
	DoneDPPTotal       float64 `json:"done_dpp_total"`
	ExpectedSaldoAkhir float64 `json:"expected_saldo_akhir"`
	DBSaldoSekarang    float64 `json:"db_saldo_sekarang"`
	Diff               float64 `json:"diff"`
}

type ReconciliationReport struct {
	JobID          int64                  `json:"job_id"`
	ExpectedRows   int                    `json:"expected_rows"`
	ExpectedTotal  int64                  `json:"expected_total"`
	DoneRows       int                    `json:"done_rows"`
	DoneTotalAmt   int64                  `json:"done_total_amt"`
	PendingRows    int                    `json:"pending_rows"`
	FailedRows     int                    `json:"failed_rows"`
	SkippedRows    int                    `json:"skipped_rows"`
	FileDoneMatch  bool                   `json:"file_done_match"`
	DBChecked      bool                   `json:"db_checked"`
	DBCheckNote    string                 `json:"db_check_note,omitempty"`
	NotesChecked   int                    `json:"notes_checked"`
	NotesMatched   int                    `json:"notes_matched"`
	NoteMismatches []NoteMismatch         `json:"note_mismatches"`
	CarChecks      []CarBalanceCheck      `json:"car_checks"`
	SupplierChecks []SupplierBalanceCheck `json:"supplier_checks"`
}

type Progress struct {
	Running bool `json:"running"`
	Done    int  `json:"done"`
	Total   int  `json:"total"`
}

// Reconcile menjalankan 4 pemeriksaan baca-saja F-15.
func (r *Runner) Reconcile(ctx context.Context, jobID int64) (*ReconciliationReport, error) {
	job, err := r.store.GetJob(ctx, jobID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, &TypedError{Type: "validation", Message: "job tidak ditemukan", Err: err}
	}
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca job: %v", err), Err: err}
	}
	rows, err := r.store.ListJobRows(ctx, jobID, "")
	if err != nil {
		return nil, &TypedError{Type: "system", Message: fmt.Sprintf("gagal membaca baris job: %v", err), Err: err}
	}

	rep := &ReconciliationReport{
		JobID:          jobID,
		ExpectedRows:   job.ExpectedRows,
		ExpectedTotal:  job.ExpectedTotal,
		PendingRows:    job.Counts.Pending,
		FailedRows:     job.Counts.Failed,
		SkippedRows:    job.Counts.Skipped,
		NoteMismatches: []NoteMismatch{},
		CarChecks:      []CarBalanceCheck{},
		SupplierChecks: []SupplierBalanceCheck{},
	}

	var doneRows []store.JobRow
	var dcsIDs []string
	chaSet := map[string]bool{}
	carExpectedDPP := map[string]float64{}
	carNoteCount := map[string]int{}
	supExpectedDPP := map[string]float64{}

	for _, row := range rows {
		if row.Status != "done" {
			continue
		}
		rep.DoneRows++
		rep.DoneTotalAmt += row.Amt
		doneRows = append(doneRows, row)
		if row.DcsID != "" {
			dcsIDs = append(dcsIDs, row.DcsID)
		}
		dppVal := effectiveDPP(row)
		upCha := strings.ToUpper(row.ChaID)
		chaSet[upCha] = true
		carExpectedDPP[upCha] += dppVal
		carNoteCount[upCha]++
		supExpectedDPP[row.SupID] += dppVal
	}
	rep.FileDoneMatch = rep.DoneRows == rep.ExpectedRows && rep.DoneTotalAmt == rep.ExpectedTotal

	branch, ok := r.cfg.Branch(job.BranchProfile)
	if !ok || branch.Host == "" || branch.Host == "ISI_HOST" || branch.Database == "" || branch.Database == "ISI_NAMA_DATABASE" {
		rep.DBCheckNote = "Rekonsiliasi ke DB IBS dilewati: profil cabang belum terkonfigurasi."
		return rep, nil
	}

	adapter, err := r.newAdapter(branch)
	if err != nil {
		rep.DBCheckNote = fmt.Sprintf("Gagal membuka koneksi baca-saja ke DB IBS: %v", err)
		return rep, nil
	}
	defer func() { _ = adapter.Close() }()

	// 2. Cek sl_dcs per dcs_id
	notesMap, err := adapter.GetNotesByIDs(ctx, dcsIDs)
	if err != nil {
		rep.DBCheckNote = fmt.Sprintf("Gagal membaca sl_dcs untuk rekonsiliasi: %v", err)
		return rep, nil
	}
	rep.DBChecked = true
	for _, row := range doneRows {
		rep.NotesChecked++
		if row.DcsID == "" {
			rep.NoteMismatches = append(rep.NoteMismatches, NoteMismatch{Seq: row.Seq, Reason: "dcs_id kosong di SQLite"})
			continue
		}
		rec, exists := notesMap[row.DcsID]
		if !exists {
			rep.NoteMismatches = append(rep.NoteMismatches, NoteMismatch{Seq: row.Seq, DcsID: row.DcsID, Reason: "dcs_id tidak ditemukan di sl_dcs"})
			continue
		}
		if rec.IsCancel != 0 {
			rep.NoteMismatches = append(rep.NoteMismatches, NoteMismatch{Seq: row.Seq, DcsID: row.DcsID, Reason: "nota berstatus batal (is_cancel != 0)"})
			continue
		}
		if !strings.EqualFold(rec.ChaID, row.ChaID) || !strings.EqualFold(rec.SupID, row.SupID) || rec.SubID != row.SubID || math.Abs(rec.Amt-float64(row.Amt)) > 0.01 {
			rep.NoteMismatches = append(rep.NoteMismatches, NoteMismatch{
				Seq:    row.Seq,
				DcsID:  row.DcsID,
				Reason: fmt.Sprintf("nilai sl_dcs (%s, %s, sub=%d, amt=%.2f) berbeda dengan file", rec.ChaID, rec.SupID, rec.SubID, rec.Amt),
			})
			continue
		}
		rep.NotesMatched++
	}

	// 3. Cek ms_sl_car.amt_others per unit
	chaList := make([]string, 0, len(chaSet))
	for c := range chaSet {
		chaList = append(chaList, c)
	}
	sort.Strings(chaList)
	carTotals, err := adapter.GetCarOthersTotals(ctx, chaList)
	if err != nil {
		rep.DBCheckNote = fmt.Sprintf("Gagal membaca ms_sl_car: %v", err)
		return rep, nil
	}
	for _, cha := range chaList {
		dbVal, found := carTotals[cha]
		exp := carExpectedDPP[cha]
		rep.CarChecks = append(rep.CarChecks, CarBalanceCheck{
			ChaID:       cha,
			NoteCount:   carNoteCount[cha],
			ExpectedDPP: exp,
			DBAmtOthers: dbVal,
			FoundInDB:   found,
			Diff:        dbVal - exp,
		})
	}

	// 4. Cek ms_sup.amt_buy awal vs sekarang
	initialSup := map[string]float64{}
	if job.SaldoAwalJSON != "" {
		_ = json.Unmarshal([]byte(job.SaldoAwalJSON), &initialSup)
	}
	supSet := map[string]bool{}
	for s := range initialSup {
		supSet[s] = true
	}
	for s := range supExpectedDPP {
		supSet[s] = true
	}
	supList := make([]string, 0, len(supSet))
	for s := range supSet {
		supList = append(supList, s)
	}
	sort.Strings(supList)
	for _, sup := range supList {
		cur, err := adapter.GetSupplierBuyTotal(ctx, sup)
		if err != nil {
			rep.DBCheckNote = fmt.Sprintf("Gagal membaca ms_sup %s: %v", sup, err)
			continue
		}
		awal := initialSup[sup]
		doneDPP := supExpectedDPP[sup]
		expAkhir := awal + doneDPP
		rep.SupplierChecks = append(rep.SupplierChecks, SupplierBalanceCheck{
			SupID:              sup,
			SaldoAwal:          awal,
			DoneDPPTotal:       doneDPP,
			ExpectedSaldoAkhir: expAkhir,
			DBSaldoSekarang:    cur,
			Diff:               cur - expAkhir,
		})
	}

	return rep, nil
}

func effectiveDPP(row store.JobRow) float64 {
	if row.DPPOut != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(row.DPPOut), 64); err == nil {
			return v
		}
	}
	amtF := float64(row.Amt)
	tax := math.Round(amtF - (amtF / (1.0 + row.Row.PerPPN/100.0)))
	return amtF - tax
}
