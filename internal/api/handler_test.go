package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/ibs"
	"ibs-debet-tool/internal/store"
)

func newTestHandler(t *testing.T, fake *ibs.Fake) *http.ServeMux {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := &config.Config{
		LogPath:  filepath.Join(dir, "app.log"),
		MaxBatch: 100,
		Branches: []config.Branch{{
			Name:             "TANGERANG",
			Label:            "Tangerang (Kaca Film)",
			Host:             "db-copy",
			Database:         "ibs_copy",
			DcsPrefix:        "2613",
			SubID:            8,
			PerPPN:           0,
			AllowedSuppliers: []string{"INT130100044"},
			ColumnMapping: map[string]config.ColumnNames{
				"cha_id": {"NO RANGKA"},
				"tgl":    {"TANGGAL"},
				"sup_id": {"SUPPLIER"},
				"amt":    {"NOMINAL"},
				"remark": {"KETERANGAN"},
			},
		}},
	}
	h := NewHandler(cfg, st, func(config.Branch) (ibs.Adapter, error) { return fake, nil })
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func TestCreateJobPreviewAndReadRows(t *testing.T) {
	fake := ibs.NewFake()
	fake.Notes[ibs.Key{ChaID: "MHK002", SupID: "INT130100044", SubID: 8, Amt: 2000000}] = []string{"2613000999"}
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("branch", "TANGERANG")
	_ = mw.WriteField("operator", "budi")
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,1500000,Unit 1\nMHK002,2026-01-16,INT130100044,2000000,Unit 2\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status diharapkan 201, didapat %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		JobID         int64  `json:"job_id"`
		ExpectedRows  int    `json:"expected_rows"`
		ExpectedTotal int64  `json:"expected_total"`
		DBCheckStatus string `json:"db_check_status"`
		Issues        []any  `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ExpectedRows != 2 || resp.ExpectedTotal != 3500000 || resp.DBCheckStatus != "checked" {
		t.Fatalf("respons preview tidak sesuai: %+v", resp)
	}
	if len(resp.Issues) != 1 {
		t.Fatalf("diharapkan 1 peringatan duplikat sl_dcs, didapat %d", len(resp.Issues))
	}

	// Cek GET /api/jobs/{id}
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d", resp.JobID), nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET job gagal: %d %s", getRec.Code, getRec.Body.String())
	}

	// Cek GET /api/jobs/{id}/rows
	rowsRec := httptest.NewRecorder()
	mux.ServeHTTP(rowsRec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d/rows?status=pending", resp.JobID), nil))
	if rowsRec.Code != http.StatusOK {
		t.Fatalf("GET rows gagal: %d %s", rowsRec.Code, rowsRec.Body.String())
	}
}

func TestCreateJobDBErrorMarksHasErrors(t *testing.T) {
	fake := ibs.NewFake()
	fake.Suppliers["INT130100044"] = false
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("branch", "TANGERANG")
	_ = mw.WriteField("operator", "budi")
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,1500000,Unit 1\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status diharapkan 201, didapat %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		HasErrors   bool   `json:"has_errors"`
		StatusLabel string `json:"status_label"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.HasErrors || resp.StatusLabel == "lolos pengecekan alat" {
		t.Fatalf("error DB seharusnya menandai has_errors=true, didapat: %+v", resp)
	}
}

func TestRunBatchReconcileAndReportAPI(t *testing.T) {
	fake := ibs.NewFake()
	fake.SupplierBuy["INT130100044"] = 100000
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("branch", "TANGERANG")
	_ = mw.WriteField("operator", "budi")
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,113000,Unit 1\nMHK002,2026-01-16,INT130100044,113000,Unit 2\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload gagal: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		JobID int64 `json:"job_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	runReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/jobs/%d/run", created.JobID), bytes.NewBufferString(`{"n":2,"operator":"tento"}`))
	runReq.Header.Set("Content-Type", "application/json")
	runRec := httptest.NewRecorder()
	mux.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusOK {
		t.Fatalf("run gagal: %d %s", runRec.Code, runRec.Body.String())
	}

	recReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d/reconciliation", created.JobID), nil)
	recRec := httptest.NewRecorder()
	mux.ServeHTTP(recRec, recReq)
	if recRec.Code != http.StatusOK {
		t.Fatalf("reconciliation gagal: %d %s", recRec.Code, recRec.Body.String())
	}

	repReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d/report.xlsx", created.JobID), nil)
	repRec := httptest.NewRecorder()
	mux.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK || repRec.Body.Len() == 0 {
		t.Fatalf("report.xlsx gagal: %d len=%d", repRec.Code, repRec.Body.Len())
	}
}

func TestCreateJobPreview_MissingCarAndWrongPrefix(t *testing.T) {
	fake := ibs.NewFake()
	fake.Profile = ibs.ProfileInfo{Host: "db-copy", Database: "ibs_copy", NextDcsID: "9999000001"}
	fake.Cars = map[string]bool{"MHK001": true} // MHK002 sengaja tidak ada
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("branch", "TANGERANG")
	_ = mw.WriteField("operator", "budi")
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,113000,Unit 1\nMHK002,2026-01-16,INT130100044,113000,Unit 2\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload gagal: %d %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		HasErrors bool `json:"has_errors"`
		Issues    []struct {
			Level string `json:"level"`
			Field string `json:"field"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.HasErrors || len(resp.Issues) != 2 {
		t.Fatalf("diharapkan 1 error prefix + 1 warning ms_sl_car, didapat: %+v", resp)
	}
}

func TestCreateJob_DefaultsBranchAndOperator(t *testing.T) {
	fake := ibs.NewFake()
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,113000,Unit 1\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload tanpa branch/operator gagal: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCheckJobDBSyncsExistingSlDcs(t *testing.T) {
	fake := ibs.NewFake()
	mux := newTestHandler(t, fake)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("operator", "tento")
	fw, _ := mw.CreateFormFile("file", "kf.csv")
	_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,113000,Unit 1\nMHK002,2026-01-16,INT130100044,113000,Unit 2\n"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload gagal: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		JobID int64 `json:"job_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// Simulasikan MHK001 sudah terinput di sl_dcs sebelumnya.
	fake.Notes[ibs.Key{ChaID: "MHK001", SupID: "INT130100044", SubID: 8, Amt: 113000}] = []string{"DC-2613000001"}

	chkReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/jobs/%d/check", created.JobID), nil)
	chkRec := httptest.NewRecorder()
	mux.ServeHTTP(chkRec, chkReq)
	if chkRec.Code != http.StatusOK {
		t.Fatalf("check gagal: %d %s", chkRec.Code, chkRec.Body.String())
	}
	var chkResp struct {
		SyncedSkipped int `json:"synced_skipped_count"`
		Job           struct {
			Counts struct {
				Pending int `json:"pending"`
				Skipped int `json:"skipped"`
			} `json:"counts"`
		} `json:"job"`
	}
	_ = json.Unmarshal(chkRec.Body.Bytes(), &chkResp)
	if chkResp.SyncedSkipped != 1 || chkResp.Job.Counts.Pending != 1 || chkResp.Job.Counts.Skipped != 1 {
		t.Fatalf("sinkronisasi cek DB salah: %+v", chkResp)
	}
}

func TestDeleteJobAPI_AllowedAndBlocked(t *testing.T) {
	fake := ibs.NewFake()
	mux := newTestHandler(t, fake)

	upload := func() int64 {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("operator", "tento")
		fw, _ := mw.CreateFormFile("file", "kf.csv")
		_, _ = fw.Write([]byte("NO RANGKA,TANGGAL,SUPPLIER,NOMINAL,KETERANGAN\nMHK001,2026-01-15,INT130100044,113000,Unit 1\n"))
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/jobs", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			JobID int64 `json:"job_id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.JobID
	}

	id1 := upload()
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/jobs/%d", id1), nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE previewed job gagal: %d %s", delRec.Code, delRec.Body.String())
	}
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d", id1), nil))
	if getRec.Code != http.StatusNotFound {
		t.Fatalf("job yang sudah dihapus seharusnya 404, didapat %d", getRec.Code)
	}

	id2 := upload()
	runReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/jobs/%d/run", id2), bytes.NewBufferString(`{"n":1,"operator":"tento"}`))
	runReq.Header.Set("Content-Type", "application/json")
	runRec := httptest.NewRecorder()
	mux.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusOK {
		t.Fatalf("run gagal: %d %s", runRec.Code, runRec.Body.String())
	}
	delRec2 := httptest.NewRecorder()
	mux.ServeHTTP(delRec2, httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/jobs/%d", id2), nil))
	if delRec2.Code != http.StatusConflict {
		t.Fatalf("DELETE job yang sudah done seharusnya 409, didapat %d: %s", delRec2.Code, delRec2.Body.String())
	}
}
