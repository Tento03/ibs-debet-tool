package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/ibs"
	"ibs-debet-tool/internal/importer"
	"ibs-debet-tool/internal/runner"
	"ibs-debet-tool/internal/store"
)

const maxUploadBytes = 16 << 20 // 16 MiB

type AdapterFactory func(config.Branch) (ibs.Adapter, error)

type Handler struct {
	cfg        *config.Config
	store      *store.Store
	newAdapter AdapterFactory
	runner     *runner.Runner
	logMu      sync.Mutex
}

func NewHandler(cfg *config.Config, st *store.Store, factory AdapterFactory) *Handler {
	if factory == nil {
		factory = func(b config.Branch) (ibs.Adapter, error) {
			return ibs.Open(b)
		}
	}
	return &Handler{
		cfg:        cfg,
		store:      st,
		newAdapter: factory,
		runner:     runner.New(cfg, st, runner.AdapterFactory(factory)),
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", h.handleHealth)
	mux.HandleFunc("GET /api/branches", h.handleBranches)
	mux.HandleFunc("GET /api/jobs", h.handleListJobs)
	mux.HandleFunc("POST /api/jobs", h.handleCreateJob)
	mux.HandleFunc("GET /api/jobs/{id}", h.handleGetJob)
	mux.HandleFunc("DELETE /api/jobs/{id}", h.handleDeleteJob)
	mux.HandleFunc("GET /api/jobs/{id}/rows", h.handleGetJobRows)
	mux.HandleFunc("POST /api/jobs/{id}/check", h.handleCheckJobDB)
	mux.HandleFunc("POST /api/jobs/{id}/run", h.handleRunJob)
	mux.HandleFunc("GET /api/jobs/{id}/reconciliation", h.handleReconciliation)
	mux.HandleFunc("GET /api/jobs/{id}/report.xlsx", h.handleReportXLSX)
	mux.HandleFunc("GET /api/jobs/{id}/progress", h.handleProgress)
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleProgress(w http.ResponseWriter, r *http.Request) {
	if jobID, ok := parseJobID(w, r); ok {
		writeJSON(w, http.StatusOK, h.runner.Progress(jobID))
	}
}

// Daftar profil cabang TANPA password (PRD bagian 7 & F-05).
func (h *Handler) handleBranches(w http.ResponseWriter, _ *http.Request) {
	type branchView struct {
		Name             string   `json:"name"`
		Label            string   `json:"label"`
		Host             string   `json:"host"`
		Database         string   `json:"database"`
		DcsPrefix        string   `json:"dcs_prefix"`
		SubID            int      `json:"sub_id"`
		PerPPN           float64  `json:"per_ppn"`
		AllowedSuppliers []string `json:"allowed_suppliers"`
	}
	out := make([]branchView, 0, len(h.cfg.Branches))
	for _, b := range h.cfg.Branches {
		out = append(out, branchView{
			Name:             b.Name,
			Label:            b.Label,
			Host:             b.Host,
			Database:         b.Database,
			DcsPrefix:        b.DcsPrefix,
			SubID:            b.SubID,
			PerPPN:           b.PerPPN,
			AllowedSuppliers: b.AllowedSuppliers,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "validation", fmt.Sprintf("gagal membaca upload: %v", err))
		return
	}

	branchName := strings.TrimSpace(r.FormValue("branch"))
	if branchName == "" {
		branchName = strings.TrimSpace(r.FormValue("cabang"))
	}
	if branchName == "" && len(h.cfg.Branches) > 0 {
		branchName = h.cfg.Branches[0].Name
	}
	if branchName == "" {
		writeError(w, http.StatusBadRequest, "validation", "profil cabang belum dikonfigurasi")
		return
	}
	branch, ok := h.cfg.Branch(branchName)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", fmt.Sprintf("profil cabang %q tidak ditemukan", branchName))
		return
	}

	operator := strings.TrimSpace(r.FormValue("operator"))
	if operator == "" {
		operator = "IT"
	}
	if utf8.RuneCountInString(operator) > 10 {
		writeError(w, http.StatusBadRequest, "validation", "nama operator maksimal 10 karakter (F-14)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", "file CSV/XLSX wajib diunggah")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", fmt.Sprintf("gagal membaca isi file: %v", err))
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "validation", "file kosong")
		return
	}

	sum := sha256.Sum256(data)
	fileHash := hex.EncodeToString(sum[:])

	prevJobIDs, err := h.store.FindJobsByFileHash(r.Context(), fileHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal cek riwayat hash file: %v", err))
		return
	}

	parsed, err := importer.Parse(header.Filename, data, branch)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation", err.Error())
		return
	}

	// F-04: cek baca-saja ke DB IBS (profil/prefix GetId, ms_sup, ms_sl_car, & duplikat sl_dcs).
	dbCheckStatus, dbProfile, dbIssues, _ := h.runReadOnlyDBChecks(r, branch, parsed.Rows)
	for _, iss := range dbIssues {
		if iss.Level == "error" {
			parsed.HasErrors = true
		}
	}
	parsed.Issues = append(parsed.Issues, dbIssues...)

	jobID, err := h.store.CreatePreviewJob(r.Context(), store.CreateJobParams{
		FileName:      header.Filename,
		FileHash:      fileHash,
		BranchProfile: branch.Name,
		PerPPN:        branch.PerPPN,
		ExpectedRows:  parsed.ExpectedRows,
		ExpectedTotal: parsed.ExpectedTotal,
		CreatedBy:     operator,
	}, parsed.Rows)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal menyimpan preview ke SQLite: %v", err))
		return
	}

	h.appendLog(operator, branch.Name, "preview_uploaded", &jobID, map[string]any{
		"file_name":      header.Filename,
		"file_hash":      fileHash,
		"expected_rows":  parsed.ExpectedRows,
		"expected_total": parsed.ExpectedTotal,
		"has_errors":     parsed.HasErrors,
		"db_check":       dbCheckStatus,
	})

	statusLabel := "lolos pengecekan alat"
	if parsed.HasErrors {
		statusLabel = "ada masalah — periksa daftar masalah"
	}

	type branchTarget struct {
		Name     string  `json:"name"`
		Label    string  `json:"label"`
		Host     string  `json:"host"`
		Database string  `json:"database"`
		PerPPN   float64 `json:"per_ppn"`
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"job_id":                 jobID,
		"file_name":              header.Filename,
		"file_hash":              fileHash,
		"created_by":             operator,
		"duplicate_file_warning": len(prevJobIDs) > 0,
		"previous_job_ids":       prevJobIDs,
		"status_label":           statusLabel,
		"db_check_status":        dbCheckStatus,
		"db_profile":             dbProfile,
		"has_errors":             parsed.HasErrors,
		"expected_rows":          parsed.ExpectedRows,
		"expected_total":         parsed.ExpectedTotal,
		"branch": branchTarget{
			Name:     branch.Name,
			Label:    branch.Label,
			Host:     branch.Host,
			Database: branch.Database,
			PerPPN:   branch.PerPPN,
		},
		"supplier_summary": parsed.SupplierSummary,
		"nominal_summary":  parsed.NominalSummary,
		"issues":           parsed.Issues,
	})
}

func (h *Handler) runReadOnlyDBChecks(r *http.Request, branch config.Branch, rows []ibs.Row) (string, *ibs.ProfileInfo, []importer.Issue, map[int]string) {
	if branch.Host == "" || branch.Host == "ISI_HOST" || branch.Database == "" || branch.Database == "ISI_NAMA_DATABASE" {
		return "skipped_unconfigured", nil, []importer.Issue{{
			Level:   "warning",
			Field:   "db_check",
			Message: "Cek baca-saja ke DB IBS dilewati: host/database profil cabang belum diisi.",
		}}, nil
	}

	adapter, err := h.newAdapter(branch)
	if err != nil {
		return "skipped_error", nil, []importer.Issue{{
			Level:   "warning",
			Field:   "db_check",
			Message: fmt.Sprintf("Gagal membuka koneksi baca-saja ke DB IBS: %v", err),
		}}, nil
	}
	defer func() { _ = adapter.Close() }()

	var issues []importer.Issue
	existingBySeq := map[int]string{}

	// F-10 preview: cocokkan hostname/database & preview prefix dcs_id dari GetId (baca-saja).
	var profilePtr *ibs.ProfileInfo
	if info, err := adapter.CheckProfile(r.Context()); err != nil {
		issues = append(issues, importer.Issue{
			Level:   "warning",
			Field:   "profile",
			Message: fmt.Sprintf("Gagal cek profil/prefix GetId di DB IBS: %v", err),
		})
	} else {
		profilePtr = &info
		if err := runner.VerifyProfileInfo(branch, info); err != nil {
			issues = append(issues, importer.Issue{
				Level:   "error",
				Field:   "profile",
				Message: err.Error(),
			})
		} else if branch.DcsPrefix != "" && info.NextDcsID == "" {
			issues = append(issues, importer.Issue{
				Level:   "warning",
				Field:   "dcs_prefix",
				Message: "Preview calon dcs_id (GetId) belum terbaca — cek sy_const / sy_id / sbm_sys.instance di DB target.",
			})
		}
	}

	checkedSup := map[string]bool{}
	for _, row := range rows {
		if row.SupID == "" || checkedSup[row.SupID] {
			continue
		}
		checkedSup[row.SupID] = true
		ok, err := adapter.SupplierExists(r.Context(), row.SupID)
		if errors.Is(err, ibs.ErrNotImplemented) {
			return "skipped_stub", profilePtr, append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: "Cek baca-saja ke DB IBS dilewati: query sl_dcs/ms_sup menunggu verifikasi salinan database.",
			}), existingBySeq
		}
		if err != nil {
			return "skipped_error", profilePtr, append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: fmt.Sprintf("Gagal cek supplier di DB IBS: %v", err),
			}), existingBySeq
		}
		if !ok {
			issues = append(issues, importer.Issue{
				Seq:     row.Seq,
				Level:   "error",
				Field:   "sup_id",
				Message: fmt.Sprintf("Supplier %q tidak terdaftar di ms_sup", row.SupID),
			})
		}
	}

	// Cek keberadaan cha_id di ms_sl_car (baca-saja) agar typo nomor rangka terdeteksi sebelum eksekusi.
	chaSet := map[string]bool{}
	chaList := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ChaID != "" && !chaSet[row.ChaID] {
			chaSet[row.ChaID] = true
			chaList = append(chaList, row.ChaID)
		}
	}
	if len(chaList) > 0 {
		foundCars, err := adapter.GetCarOthersTotals(r.Context(), chaList)
		if err != nil {
			issues = append(issues, importer.Issue{
				Level:   "warning",
				Field:   "ms_sl_car",
				Message: fmt.Sprintf("Gagal cek daftar nomor rangka di ms_sl_car: %v", err),
			})
		} else {
			for _, row := range rows {
				if row.ChaID == "" {
					continue
				}
				if _, ok := foundCars[strings.ToUpper(row.ChaID)]; !ok {
					issues = append(issues, importer.Issue{
						Seq:     row.Seq,
						Level:   "warning",
						Field:   "ms_sl_car",
						Message: fmt.Sprintf("No rangka %q tidak ditemukan di ms_sl_car (UPDATE amt_others di InsertSlDcs tidak akan berdampak)", row.ChaID),
					})
				}
			}
		}
	}

	for _, row := range rows {
		if row.ChaID == "" || row.SupID == "" || row.Amt <= 0 {
			continue
		}
		existing, err := adapter.FindByKey(r.Context(), row.Key())
		if errors.Is(err, ibs.ErrNotImplemented) {
			return "skipped_stub", profilePtr, append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: "Cek duplikat sl_dcs dilewati: struktur sl_dcs menunggu verifikasi salinan database.",
			}), existingBySeq
		}
		if err != nil {
			return "skipped_error", profilePtr, append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: fmt.Sprintf("Gagal cek duplikat sl_dcs: %v", err),
			}), existingBySeq
		}
		if len(existing) > 0 {
			existingBySeq[row.Seq] = existing[0]
			issues = append(issues, importer.Issue{
				Seq:     row.Seq,
				Level:   "warning",
				Field:   "sl_dcs",
				Message: fmt.Sprintf("Sudah ada di sl_dcs (dcs_id: %s)", strings.Join(existing, ", ")),
			})
		}
	}

	return "checked", profilePtr, issues, existingBySeq
}

// handleCheckJobDB mengecek ulang baris pending di SQLite ke DB IBS (hanya SELECT) dan menandai baris yang sudah ada di sl_dcs sebagai skipped.
func (h *Handler) handleCheckJobDB(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	job, err := h.store.GetJob(r.Context(), jobID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "validation", "job tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal mengambil job: %v", err))
		return
	}
	branch, exists := h.cfg.Branch(job.BranchProfile)
	if !exists {
		writeError(w, http.StatusBadRequest, "validation", fmt.Sprintf("profil cabang %q tidak ditemukan", job.BranchProfile))
		return
	}

	pendingRows, err := h.store.ListJobRows(r.Context(), jobID, "pending")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal mengambil baris pending: %v", err))
		return
	}
	ibsRows := make([]ibs.Row, 0, len(pendingRows))
	rowBySeq := make(map[int]store.JobRow, len(pendingRows))
	for _, jr := range pendingRows {
		ibsRows = append(ibsRows, jr.Row)
		rowBySeq[jr.Seq] = jr
	}

	dbCheckStatus, dbProfile, dbIssues, existingBySeq := h.runReadOnlyDBChecks(r, branch, ibsRows)
	hasErrors := false
	for _, iss := range dbIssues {
		if iss.Level == "error" {
			hasErrors = true
			break
		}
	}

	syncedSkipped := 0
	for seq, dcsID := range existingBySeq {
		if jr, ok := rowBySeq[seq]; ok {
			if err := h.store.MarkRowSkipped(r.Context(), jr.ID, dcsID, fmt.Sprintf("sudah ada di sl_dcs (%s)", dcsID), 0, "cek-db"); err != nil {
				writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal sinkronisasi status skipped: %v", err))
				return
			}
			syncedSkipped++
		}
	}
	if syncedSkipped > 0 {
		_, _ = h.store.RefreshJobStatus(r.Context(), jobID)
		job, _ = h.store.GetJob(r.Context(), jobID)
	}

	statusLabel := "lolos pengecekan alat"
	if hasErrors {
		statusLabel = "ada masalah — periksa daftar masalah"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"job":                  job,
		"db_check_status":      dbCheckStatus,
		"db_profile":           dbProfile,
		"status_label":         statusLabel,
		"has_errors":           hasErrors,
		"synced_skipped_count": syncedSkipped,
		"issues":               dbIssues,
	})
}

func (h *Handler) handleGetJob(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	job, err := h.store.GetJob(r.Context(), jobID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "validation", "job tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal mengambil job: %v", err))
		return
	}

	var branchMeta map[string]any
	if b, exists := h.cfg.Branch(job.BranchProfile); exists {
		branchMeta = map[string]any{
			"name":     b.Name,
			"label":    b.Label,
			"host":     b.Host,
			"database": b.Database,
			"per_ppn":  b.PerPPN,
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"job":    job,
		"branch": branchMeta,
	})
}

func (h *Handler) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	deleted, err := h.store.DeleteUnstartedJob(r.Context(), jobID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "validation", "job tidak ditemukan")
		return
	}
	if errors.Is(err, store.ErrJobHasExecutedRows) {
		writeError(w, http.StatusConflict, "validation", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal menghapus job: %v", err))
		return
	}
	h.appendLog(deleted.CreatedBy, deleted.BranchProfile, "job_deleted", &jobID, map[string]any{
		"file_name": deleted.FileName,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"job_id":  jobID,
	})
}

func (h *Handler) handleGetJobRows(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	if _, err := h.store.GetJob(r.Context(), jobID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "validation", "job tidak ditemukan")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal memeriksa job: %v", err))
		return
	}

	status := strings.TrimSpace(r.URL.Query().Get("status"))
	rows, err := h.store.ListJobRows(r.Context(), jobID, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal mengambil baris job: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job_id": jobID,
		"rows":   rows,
	})
}

func (h *Handler) handleListJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.store.ListJobs(r.Context(), 20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "system", fmt.Sprintf("gagal mengambil daftar job: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"max_batch": h.cfg.MaxBatch,
		"jobs":      jobs,
	})
}

func (h *Handler) handleRunJob(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	var req struct {
		N        int    `json:"n"`
		Operator string `json:"operator"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "validation", "body JSON tidak valid (butuh {n, operator})")
		return
	}

	res, err := h.runner.RunBatch(r.Context(), jobID, req.N, req.Operator)
	if err != nil {
		h.writeRunnerError(w, err)
		return
	}

	op := strings.TrimSpace(req.Operator)
	if op == "" && res.Job != nil {
		op = res.Job.CreatedBy
	}
	branchName := ""
	if res.Job != nil {
		branchName = res.Job.BranchProfile
	}
	h.appendLog(op, branchName, "batch_run", &jobID, map[string]any{
		"batch_no":         res.BatchNo,
		"requested_n":      res.RequestedN,
		"executed_n":       res.ExecutedN,
		"ok_n":             res.OkN,
		"skipped_n":        res.SkippedN,
		"failed_n":         res.FailedN,
		"stopped_on_error": res.StoppedOnError,
		"stop_reason":      res.StopReason,
	})
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleReconciliation(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	rep, err := h.runner.Reconcile(r.Context(), jobID)
	if err != nil {
		h.writeRunnerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (h *Handler) handleReportXLSX(w http.ResponseWriter, r *http.Request) {
	jobID, ok := parseJobID(w, r)
	if !ok {
		return
	}
	data, fileName, err := h.runner.ExportReportXLSX(r.Context(), jobID)
	if err != nil {
		h.writeRunnerError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) writeRunnerError(w http.ResponseWriter, err error) {
	var te *runner.TypedError
	if errors.As(err, &te) {
		status := http.StatusInternalServerError
		switch te.Type {
		case "validation":
			if errors.Is(err, runner.ErrBranchBusy) {
				status = http.StatusConflict
			} else {
				status = http.StatusBadRequest
			}
		case "procedure":
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, te.Type, te.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, "system", err.Error())
}

func (h *Handler) appendLog(operator, branch, action string, jobID *int64, detail any) {
	if h.cfg.LogPath == "" {
		return
	}
	h.logMu.Lock()
	defer h.logMu.Unlock()

	if dir := filepath.Dir(h.cfg.LogPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}
	f, err := os.OpenFile(h.cfg.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	entry := map[string]any{
		"ts":       time.Now().Format(time.RFC3339),
		"operator": operator,
		"branch":   branch,
		"action":   action,
		"job_id":   jobID,
		"detail":   detail,
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
}

func parseJobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "id job tidak valid")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, errType, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"type":    errType,
			"message": message,
		},
	})
}
