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
	"ibs-debet-tool/internal/store"
)

const maxUploadBytes = 16 << 20 // 16 MiB

type AdapterFactory func(config.Branch) (ibs.Adapter, error)

type Handler struct {
	cfg        *config.Config
	store      *store.Store
	newAdapter AdapterFactory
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
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", h.handleHealth)
	mux.HandleFunc("GET /api/branches", h.handleBranches)
	mux.HandleFunc("POST /api/jobs", h.handleCreateJob)
	mux.HandleFunc("GET /api/jobs/{id}", h.handleGetJob)
	mux.HandleFunc("GET /api/jobs/{id}/rows", h.handleGetJobRows)
}

func (h *Handler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
	if branchName == "" {
		writeError(w, http.StatusBadRequest, "validation", "cabang wajib dipilih")
		return
	}
	branch, ok := h.cfg.Branch(branchName)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", fmt.Sprintf("profil cabang %q tidak ditemukan", branchName))
		return
	}

	operator := strings.TrimSpace(r.FormValue("operator"))
	if operator == "" {
		writeError(w, http.StatusBadRequest, "validation", "nama operator wajib diisi")
		return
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

	// F-04: cek baca-saja ke DB IBS (supplier terdaftar & duplikat di sl_dcs).
	dbCheckStatus, dbIssues := h.runReadOnlyDBChecks(r, branch, parsed.Rows)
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

func (h *Handler) runReadOnlyDBChecks(r *http.Request, branch config.Branch, rows []ibs.Row) (string, []importer.Issue) {
	if branch.Host == "" || branch.Host == "ISI_HOST" || branch.Database == "" || branch.Database == "ISI_NAMA_DATABASE" {
		return "skipped_unconfigured", []importer.Issue{{
			Level:   "warning",
			Field:   "db_check",
			Message: "Cek baca-saja ke DB IBS dilewati: host/database profil cabang belum diisi.",
		}}
	}

	adapter, err := h.newAdapter(branch)
	if err != nil {
		return "skipped_error", []importer.Issue{{
			Level:   "warning",
			Field:   "db_check",
			Message: fmt.Sprintf("Gagal membuka koneksi baca-saja ke DB IBS: %v", err),
		}}
	}
	defer func() { _ = adapter.Close() }()

	var issues []importer.Issue
	checkedSup := map[string]bool{}
	for _, row := range rows {
		if row.SupID == "" || checkedSup[row.SupID] {
			continue
		}
		checkedSup[row.SupID] = true
		ok, err := adapter.SupplierExists(r.Context(), row.SupID)
		if errors.Is(err, ibs.ErrNotImplemented) {
			return "skipped_stub", []importer.Issue{{
				Level:   "warning",
				Field:   "db_check",
				Message: "Cek baca-saja ke DB IBS dilewati: query sl_dcs/ms_sup menunggu verifikasi salinan database.",
			}}
		}
		if err != nil {
			return "skipped_error", []importer.Issue{{
				Level:   "warning",
				Field:   "db_check",
				Message: fmt.Sprintf("Gagal cek supplier di DB IBS: %v", err),
			}}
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

	for _, row := range rows {
		if row.ChaID == "" || row.SupID == "" || row.Amt <= 0 {
			continue
		}
		existing, err := adapter.FindByKey(r.Context(), row.Key())
		if errors.Is(err, ibs.ErrNotImplemented) {
			return "skipped_stub", append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: "Cek duplikat sl_dcs dilewati: struktur sl_dcs menunggu verifikasi salinan database.",
			})
		}
		if err != nil {
			return "skipped_error", append(issues, importer.Issue{
				Level:   "warning",
				Field:   "db_check",
				Message: fmt.Sprintf("Gagal cek duplikat sl_dcs: %v", err),
			})
		}
		if len(existing) > 0 {
			issues = append(issues, importer.Issue{
				Seq:     row.Seq,
				Level:   "warning",
				Field:   "sl_dcs",
				Message: fmt.Sprintf("Sudah ada di sl_dcs (dcs_id: %s)", strings.Join(existing, ", ")),
			})
		}
	}

	return "checked", issues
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
