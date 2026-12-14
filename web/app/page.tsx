"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { BatchPicker, Modal, Tab } from "./ui";

type Branch = {
  name: string;
  label: string;
  host: string;
  database: string;
  dcs_prefix: string;
  sub_id: number;
  per_ppn: number;
};

type Issue = {
  seq?: number;
  source_row?: number;
  level: "error" | "warning";
  field?: string;
  message: string;
};

type SupplierSummary = {
  sup_id: string;
  count: number;
  total_amt: number;
};

type NominalSummary = {
  amt: number;
  count: number;
  total_amt: number;
};

type StatusCounts = {
  pending: number;
  running: number;
  done: number;
  failed: number;
  skipped: number;
  total: number;
};

type JobSummary = {
  id: number;
  file_name: string;
  file_hash: string;
  branch_profile: string;
  status: string;
  per_ppn: number;
  expected_rows: number;
  expected_total: number;
  next_batch_no: number;
  created_by: string;
  created_at: string;
  counts: StatusCounts;
};

type PreviewResponse = {
  job_id: number;
  file_name: string;
  file_hash: string;
  created_by: string;
  duplicate_file_warning: boolean;
  previous_job_ids?: number[];
  status_label: string;
  db_check_status: string;
  db_profile?: {
    host: string;
    database: string;
    next_dcs_id?: string;
  } | null;
  has_errors: boolean;
  expected_rows: number;
  expected_total: number;
  branch: {
    name: string;
    label: string;
    host: string;
    database: string;
    per_ppn: number;
  };
  supplier_summary: SupplierSummary[];
  nominal_summary: NominalSummary[];
  issues: Issue[] | null;
};

type JobRow = {
  id: number;
  seq: number;
  cha_id: string;
  sup_id: string;
  sub_id: number;
  amt: number;
  status: string;
  dcs_id?: string;
  dpp_out?: string;
  tax_out?: string;
  err_msg?: string;
  batch_no?: number;
  operator?: string;
  row: {
    tgl: string;
    sub_id2: number;
    sub_id3: number;
    per_ppn: number;
    remark: string;
  };
};

type BatchRowOutcome = {
  seq: number;
  cha_id: string;
  amt: number;
  status: string;
  dcs_id?: string;
  dpp_out?: string;
  tax_out?: string;
  err_msg?: string;
};

type RunResult = {
  job_id: number;
  batch_no: number;
  requested_n: number;
  executed_n: number;
  ok_n: number;
  skipped_n: number;
  failed_n: number;
  stopped_on_error: boolean;
  stop_reason?: string;
  stop_error_type?: string;
  outcomes: BatchRowOutcome[];
  job: JobSummary;
};

type ReconciliationReport = {
  job_id: number;
  expected_rows: number;
  expected_total: number;
  done_rows: number;
  done_total_amt: number;
  pending_rows: number;
  failed_rows: number;
  skipped_rows: number;
  file_done_match: boolean;
  db_checked: boolean;
  db_check_note?: string;
  notes_checked: number;
  notes_matched: number;
  note_mismatches: { seq: number; dcs_id: string; reason: string }[];
  car_checks: {
    cha_id: string;
    note_count: number;
    expected_dpp: number;
    db_amt_others: number;
    found_in_db: boolean;
    diff: number;
  }[];
  supplier_checks: {
    sup_id: string;
    saldo_awal: number;
    done_dpp_total: number;
    expected_saldo_akhir: number;
    db_saldo_sekarang: number;
    diff: number;
  }[];
};

function formatRp(n: number): string {
  return "Rp " + new Intl.NumberFormat("id-ID").format(n);
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function formatStatusLabel(raw: string): string {
  const s = (raw || "").trim().toLowerCase();
  if (!s) return "-";
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function statusClass(status: string): string {
  switch ((status || "").toLowerCase()) {
    case "done":
      return "status-text status-ok";
    case "failed":
    case "error":
      return "status-text status-err";
    case "skipped":
    case "running":
    case "warning":
      return "status-text status-warn";
    default:
      return "status-text status-neutral";
  }
}

function StatusText({ value }: { value: string }) {
  return (
    <span className={statusClass(value)}>
      <span className="status-dot" />
      {formatStatusLabel(value)}
    </span>
  );
}

function paginateItems<T>(items: T[], page: number, pageSize: number): { slice: T[]; totalPages: number; currentPage: number } {
  const totalPages = Math.max(1, Math.ceil(items.length / pageSize));
  const currentPage = Math.min(Math.max(1, page), totalPages);
  const start = (currentPage - 1) * pageSize;
  return {
    slice: items.slice(start, start + pageSize),
    totalPages,
    currentPage,
  };
}

function Pagination({
  totalItems,
  pageSize,
  currentPage,
  onPageChange,
}: {
  totalItems: number;
  pageSize: number;
  currentPage: number;
  onPageChange: (nextPage: number) => void;
}) {
  if (totalItems <= pageSize) return null;
  const totalPages = Math.max(1, Math.ceil(totalItems / pageSize));
  const safePage = Math.min(Math.max(1, currentPage), totalPages);
  const start = (safePage - 1) * pageSize + 1;
  const end = Math.min(totalItems, safePage * pageSize);

  return (
    <div className="pagination">
      <span>
        Menampilkan {start}–{end} dari {new Intl.NumberFormat("id-ID").format(totalItems)} data
      </span>
      <div className="pagination-controls">
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          disabled={safePage <= 1}
          onClick={() => onPageChange(1)}
        >
          Awal
        </button>
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          disabled={safePage <= 1}
          onClick={() => onPageChange(safePage - 1)}
        >
          Sebelumnya
        </button>
        <span className="pagination-page">
          Hal {safePage} / {totalPages}
        </span>
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          disabled={safePage >= totalPages}
          onClick={() => onPageChange(safePage + 1)}
        >
          Berikutnya
        </button>
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          disabled={safePage >= totalPages}
          onClick={() => onPageChange(totalPages)}
        >
          Akhir
        </button>
      </div>
    </div>
  );
}

export default function Home() {
  const [branches, setBranches] = useState<Branch[]>([]);
  const [selectedBranch, setSelectedBranch] = useState("");
  const [recentJobs, setRecentJobs] = useState<JobSummary[]>([]);
  const [maxBatch, setMaxBatch] = useState(100);
  const [operator, setOperator] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const [activeJob, setActiveJob] = useState<JobSummary | null>(null);
  const [activeBranchMeta, setActiveBranchMeta] = useState<PreviewResponse["branch"] | null>(null);
  const [preview, setPreview] = useState<PreviewResponse | null>(null);
  const [checkNote, setCheckNote] = useState<string | null>(null);
  const [checkIssues, setCheckIssues] = useState<Issue[] | null>(null);
  const [checkProfile, setCheckProfile] = useState<PreviewResponse["db_profile"] | null>(null);
  const [rows, setRows] = useState<JobRow[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [loadingRows, setLoadingRows] = useState(false);

  const [batchN, setBatchN] = useState("5");
  const [runOperator, setRunOperator] = useState("");
  const [runningBatch, setRunningBatch] = useState(false);
  const [lastRun, setLastRun] = useState<RunResult | null>(null);

  const [reconciliation, setReconciliation] = useState<ReconciliationReport | null>(null);
  const [loadingRec, setLoadingRec] = useState(false);
  const [deletingJobID, setDeletingJobID] = useState<number | null>(null);

  // Pagination state per list
  const [jobsPage, setJobsPage] = useState(1);
  const [supPage, setSupPage] = useState(1);
  const [nomPage, setNomPage] = useState(1);
  const [issuesPage, setIssuesPage] = useState(1);
  const [outcomesPage, setOutcomesPage] = useState(1);
  const [rowsPage, setRowsPage] = useState(1);
  const [recSupPage, setRecSupPage] = useState(1);
  const [recMismatchPage, setRecMismatchPage] = useState(1);

  const [tab, setTab] = useState<Tab>("periksa");
  const [confirming, setConfirming] = useState(false);
  const [detail, setDetail] = useState(false);
  const [query, setQuery] = useState("");
  const [view, setView] = useState("");
  const [progress, setProgress] = useState({ done: 0, total: 0 });
  const [checkedAt, setCheckedAt] = useState("");
  const [stale, setStale] = useState(false);

  useEffect(() => {
    if (!runningBatch) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [runningBatch]);

  const loadRecentJobs = useCallback(async () => {
    try {
      const res = await fetch("/api/jobs");
      if (!res.ok) return;
      const data = await res.json();
      setRecentJobs(data.jobs || []);
      if (data.max_batch) setMaxBatch(data.max_batch);
    } catch {
      // Abaikan kegagalan awal daftar riwayat.
    }
  }, []);

  const loadJobRows = useCallback(async (jobID: number, status: string) => {
    setLoadingRows(true);
    try {
      const qs = status ? `?status=${encodeURIComponent(status)}` : "";
      const rowsRes = await fetch(`/api/jobs/${jobID}/rows${qs}`);
      if (rowsRes.ok) {
        const rowsJson = await rowsRes.json();
        setRows(rowsJson.rows || []);
        setRowsPage(1);
      }
    } finally {
      setLoadingRows(false);
    }
  }, []);

  const clearJobView = useCallback(() => {
    setActiveJob(null);
    setActiveBranchMeta(null);
    setPreview(null);
    setCheckNote(null);
    setCheckIssues(null);
    setCheckProfile(null);
    setRows([]);
    setLastRun(null);
    setReconciliation(null);
    setProgress({ done: 0, total: 0 });
    setFile(null);
    setErrorMsg(null);
    void loadRecentJobs();
  }, [loadRecentJobs]);

  const openExistingJob = useCallback(async (jobID: number, pushHistory = true) => {
    setErrorMsg(null);
    setPreview(null);
    setCheckNote(null);
    setCheckIssues(null);
    setCheckProfile(null);
    setLastRun(null);
    setReconciliation(null);
    setStatusFilter("");
    setRowsPage(1);
    try {
      const res = await fetch(`/api/jobs/${jobID}`);
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(data?.error?.message || "Gagal membuka job");
        return;
      }
      const job = data.job as JobSummary;
      setActiveJob(job);
      const c = job.counts;
      setTab(c.done + c.failed + c.skipped === 0 ? "periksa" : c.pending > 0 ? "input" : "rekon");
      setStale(false);
      setProgress({ done: 0, total: 0 });
      setActiveBranchMeta(data.branch || null);
      setRunOperator(job.created_by === "IT" ? "" : job.created_by);
      if (pushHistory && typeof window !== "undefined") {
        window.history.pushState({ jobId: job.id }, "", `/?job=${job.id}`);
      }
      await loadJobRows(job.id, "");
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal membuka job");
    }
  }, [loadJobRows]);

  useEffect(() => {
    fetch("/api/branches")
      .then(async (res) => {
        if (!res.ok) return;
        const data = (await res.json()) as Branch[];
        setBranches(data);
        if (data.length > 0) {
          setSelectedBranch(data[0].name);
        }
      })
      .catch(() => {
        // Abaikan jika gagal memuat daftar profil awal.
      });
    void loadRecentJobs();
    if (typeof window === "undefined") return;

    const initialJobID = Number(new URLSearchParams(window.location.search).get("job"));
    if (initialJobID > 0) {
      void openExistingJob(initialJobID, false);
    }

    const handlePopState = () => {
      const nextJobID = Number(new URLSearchParams(window.location.search).get("job"));
      if (nextJobID > 0) {
        void openExistingJob(nextJobID, false);
      } else {
        clearJobView();
      }
    };
    window.addEventListener("popstate", handlePopState);
    return () => window.removeEventListener("popstate", handlePopState);
  }, [loadRecentJobs, openExistingJob, clearJobView]);

  async function handleUpload(e: FormEvent) {
    e.preventDefault();
    setErrorMsg(null);

    if (!operator.trim()) {
      setErrorMsg("Nama operator wajib diisi (maks 10 karakter).");
      return;
    }
    if (!file) {
      setErrorMsg("Pilih file .csv atau .xlsx terlebih dahulu.");
      return;
    }

    const form = new FormData();
    if (selectedBranch) {
      form.append("branch", selectedBranch);
    }
    form.append("operator", operator.trim());
    form.append("file", file);

    setSubmitting(true);
    try {
      const res = await fetch("/api/jobs", { method: "POST", body: form });
      const data = await res.json();
      if (!res.ok) {
        const msg = data?.error?.message || "Gagal memproses file";
        setErrorMsg(`[${data?.error?.type || "error"}] ${msg}`);
        return;
      }

      const p = data as PreviewResponse;
      setPreview(p);
      setTab("periksa");
      setStale(false);
      setActiveBranchMeta(p.branch);
      setRunOperator(p.created_by === "IT" ? "" : p.created_by);
      setCheckNote(null);
      setCheckIssues(null);
      setCheckProfile(p.db_profile || null);
      setLastRun(null);
      setReconciliation(null);
      setStatusFilter("");
      setSupPage(1);
      setNomPage(1);
      setIssuesPage(1);
      setRowsPage(1);

      const jobRes = await fetch(`/api/jobs/${p.job_id}`);
      if (jobRes.ok) {
        const jobJson = await jobRes.json();
        setActiveJob(jobJson.job);
      }
      if (typeof window !== "undefined") {
        window.history.pushState({ jobId: p.job_id }, "", `/?job=${p.job_id}`);
      }
      await loadJobRows(p.job_id, "");
      await loadRecentJobs();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Terjadi kesalahan jaringan");
    } finally {
      setSubmitting(false);
    }
  }

  async function handleRunBatch() {
    setConfirming(false);
    if (!activeJob) return;
    setErrorMsg(null);
    setRunningBatch(true);
    setProgress({ done: 0, total: 0 });
    let timer: number | undefined;
    try {
      const check = await handleCheckJobDB();
      if (!check) return;
      if ((check.issues || []).some((i: Issue) => i.level === "error") || check.job?.counts.pending === 0) {
        setErrorMsg("Input dibatalkan: cek DB menemukan masalah atau tidak ada baris pending. Lihat tab Periksa.");
        return;
      }
      const before: StatusCounts = (check.job || activeJob).counts;
      timer = window.setInterval(async () => {
        const r = await fetch(`/api/jobs/${activeJob.id}/progress`).catch(() => null);
        if (!r?.ok) return;
        const p = await r.json();
        if (p.running) setProgress(p);
      }, 200);
      const res = await fetch(`/api/jobs/${activeJob.id}/run`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          n: Number(batchN),
          operator: runOperator.trim(),
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        const msg = data?.error?.message || "Gagal menjalankan batch";
        setErrorMsg(`[${data?.error?.type || "error"}] ${msg}`);
        return;
      }
      const runOut = data as RunResult;
      setLastRun(runOut);
      const total = Math.min(runOut.requested_n, (check.job || activeJob).counts.pending);
      setProgress({ done: runOut.ok_n + runOut.skipped_n, total });
      if (reconciliation) setStale(true);
      setOutcomesPage(1);
      if (runOut.job) {
        setActiveJob(runOut.job);
      }
      await loadJobRows(activeJob.id, statusFilter);
      await loadRecentJobs();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Terjadi kesalahan jaringan saat eksekusi");
    } finally {
      window.clearInterval(timer);
      setRunningBatch(false);
    }
  }

  async function handleReconcile() {
    if (!activeJob) return;
    setErrorMsg(null);
    setLoadingRec(true);
    try {
      const res = await fetch(`/api/jobs/${activeJob.id}/reconciliation`);
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(`[${data?.error?.type || "error"}] ${data?.error?.message || "Gagal rekonsiliasi"}`);
        return;
      }
      setReconciliation(data as ReconciliationReport);
      setRecSupPage(1);
      setStale(false);
      setCheckedAt(new Date().toLocaleString("id-ID"));
      setRecMismatchPage(1);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal memuat rekonsiliasi");
    } finally {
      setLoadingRec(false);
    }
  }

  async function handleCheckJobDB() {
    if (!activeJob) return;
    setErrorMsg(null);
    try {
      const res = await fetch(`/api/jobs/${activeJob.id}/check`, { method: "POST" });
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(`[${data?.error?.type || "error"}] ${data?.error?.message || "Gagal cek DB"}`);
        return;
      }
      if (data.job) {
        setActiveJob(data.job as JobSummary);
      }
      setCheckProfile(data.db_profile || null);
      setCheckIssues(data.issues || []);
      setIssuesPage(1);
      setCheckNote(
        `Cek DB selesai (${data.db_check_status}): ${data.synced_skipped_count || 0} baris yang sudah ada di sl_dcs ditandai Skipped.`
      );
      await loadJobRows(activeJob.id, statusFilter);
      await loadRecentJobs();
      return data;
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal mengecek DB");
    }
  }

  async function handleDeleteJob(j: JobSummary) {
    if (!window.confirm(`Hapus riwayat job "${j.file_name}" dari SQLite?`)) {
      return;
    }
    setErrorMsg(null);
    setDeletingJobID(j.id);
    try {
      const res = await fetch(`/api/jobs/${j.id}`, { method: "DELETE" });
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(`[${data?.error?.type || "error"}] ${data?.error?.message || "Gagal menghapus job"}`);
        return;
      }
      await loadRecentJobs();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal menghapus job");
    } finally {
      setDeletingJobID(null);
    }
  }

  function resetToUpload() {
    clearJobView();
    if (typeof window !== "undefined" && window.location.search) {
      window.history.pushState({}, "", "/");
    }
  }

  const activeIssues = checkIssues ?? preview?.issues ?? null;
  const jobsPaged = paginateItems(recentJobs, jobsPage, 8);
  const issuesPaged = paginateItems(activeIssues || [], issuesPage, 10);
  const outcomesPaged = paginateItems(lastRun?.outcomes || [], outcomesPage, 10);
  const recSupPaged = paginateItems(reconciliation?.supplier_checks || [], recSupPage, 10);
  const recMismatchPaged = paginateItems(reconciliation?.note_mismatches || [], recMismatchPage, 10);

  const group = (key: (r: JobRow) => string) => {
    const m = new Map<string, { count: number; total_amt: number }>();
    rows.forEach((r) => {
      const g = m.get(key(r)) || { count: 0, total_amt: 0 };
      m.set(key(r), { count: g.count + 1, total_amt: g.total_amt + r.amt });
    });
    return [...m];
  };
  const supList = group((r) => r.sup_id).map(([sup_id, g]) => ({ sup_id, ...g }));
  const nomList = group((r) => String(r.amt)).map(([amt, g]) => ({ amt: Number(amt), ...g }));
  const supP = paginateItems(supList, supPage, 5);
  const nomP = paginateItems(nomList, nomPage, 5);
  const q = query.trim().toLowerCase();
  const shown = rows.filter((r) => (!view || r.status === view) && (!q || `${r.cha_id} ${r.dcs_id || ""}`.toLowerCase().includes(q)));
  const shownPaged = paginateItems(shown, rowsPage, 25);
  const failed = rows.filter((r) => r.status === "failed");
  const hasErrors = !!preview?.has_errors || !!activeIssues?.some((i) => i.level === "error");
  const counts = activeJob?.counts;
  const limit = Math.min(maxBatch, counts?.pending || 0);
  const n = Number(batchN);
  const host = activeBranchMeta?.host || "-";
  const database = activeBranchMeta?.database || "-";
  const rec = reconciliation;
  const badCars = rec?.car_checks.filter((c) => !c.found_in_db || c.diff !== 0) || [];
  const diffs = (rec?.note_mismatches.length || 0) + badCars.length + (rec?.supplier_checks.filter((c) => c.diff !== 0).length || 0);
  const verdict = !rec ? null
    : stale ? ["warn", "Perlu dicek ulang: ada batch baru setelah pengecekan."]
      : !rec.db_checked ? ["warn", "Database belum dicek."]
        : diffs > 0 ? ["err", `Ada ${diffs} selisih.`]
          : !rec.file_done_match ? ["warn", "Belum lengkap: belum semua baris berstatus done."]
            : ["ok", "Cocok semua."];

  return (
    <div className="container">
      <header className="header">
        <div>
          <h1>Alat Input Nota Debet IBS Sales</h1>
        </div>
      </header>

      {errorMsg && <div className="alert alert-err">{errorMsg}</div>}

      {!activeJob ? (
        <>
          <section className="card">
            <h2 className="card-title">1. Unggah File Sumber</h2>
            <form onSubmit={handleUpload}>
              <div className="form-grid" style={{ marginBottom: 14 }}>
                {branches.length > 1 && (
                  <div className="field">
                    <label htmlFor="branch">Jenis Nota / Profil</label>
                    <select
                      id="branch"
                      value={selectedBranch}
                      onChange={(e) => setSelectedBranch(e.target.value)}
                    >
                      {branches.map((b) => (
                        <option key={b.name} value={b.name}>
                          {b.label || b.name}
                        </option>
                      ))}
                    </select>
                    <small>Mengunci sub_id, tarif PPN, supplier, dan pemetaan kolom.</small>
                  </div>
                )}
                <div className="field">
                  <label htmlFor="operator">Nama Operator (create_by)</label>
                  <input
                    id="operator"
                    type="text"
                    maxLength={10}
                    value={operator}
                    onChange={(e) => setOperator(e.target.value)}
                    placeholder="mis. IT (maks 10 huruf)"
                    required
                  />
                  <small>{operator.trim().length}/10 karakter · dicatat ke create_by di IBS.</small>
                </div>
              </div>

              <div className="upload-box">
                <label htmlFor="file">Pilih File CSV atau Excel (.csv / .xlsx)</label>
                <input
                  id="file"
                  type="file"
                  accept=".csv,.xlsx"
                  onChange={(e) => setFile(e.target.files?.[0] || null)}
                  required
                />
                <div className="upload-meta">
                  {file
                    ? `File terpilih: ${file.name} (${formatFileSize(file.size)})`
                    : ""}
                </div>
              </div>

              <div className="actions">
                <button className="btn btn-primary" type="submit" disabled={submitting}>
                  {submitting ? "Memproses..." : "Unggah & Preview"}
                </button>
              </div>
            </form>
          </section>

          {recentJobs.length > 0 && (
            <section className="card">
              <div className="card-header">
                <h2 className="card-title">Riwayat Job di SQLite ({recentJobs.length})</h2>
              </div>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>No</th>
                      <th>File</th>

                      <th>Status</th>
                      <th className="num">Progres</th>
                      <th className="num">Total</th>
                      <th>Aksi</th>
                    </tr>
                  </thead>
                  <tbody>
                    {jobsPaged.slice.map((j, idx) => (
                      <tr key={j.id}>
                        <td>{(jobsPaged.currentPage - 1) * 8 + idx + 1}</td>
                        <td>{j.file_name}</td>

                        <td>
                          <StatusText value={j.status} />
                        </td>
                        <td className="num mono">
                          {j.counts.done} dari {j.counts.total}{j.counts.failed > 0 && `, ${j.counts.failed} gagal`}
                        </td>
                        <td className="num">{formatRp(j.expected_total)}</td>
                        <td>
                          <div className="actions">
                            <button
                              className="btn btn-ghost btn-sm"
                              type="button"
                              onClick={() => openExistingJob(j.id)}
                            >
                              Buka
                            </button>
                            {j.counts.done === 0 && j.counts.running === 0 && (
                              <button
                                className="btn btn-danger-ghost btn-sm"
                                type="button"
                                disabled={deletingJobID === j.id}
                                onClick={() => handleDeleteJob(j)}
                              >
                                {deletingJobID === j.id ? "Menghapus..." : "Hapus"}
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <Pagination
                totalItems={recentJobs.length}
                pageSize={8}
                currentPage={jobsPaged.currentPage}
                onPageChange={setJobsPage}
              />
            </section>
          )}
        </>
      ) : (
        <>
          <div className="card job-head">
            <div className="card-header">
              <h2 className="card-title">{activeJob.file_name}</h2>
              <button type="button" className="btn btn-secondary btn-sm" disabled={runningBatch} onClick={resetToUpload}>Kembali ke riwayat</button>
            </div>
            <p>Menulis ke <strong>{host} / {database}</strong> ({activeBranchMeta?.label || activeJob.branch_profile})</p>
            <progress max={counts!.total} value={counts!.done} />
            <p>{counts!.done} dari {counts!.total} selesai, {counts!.pending} pending, {counts!.failed} gagal, {counts!.skipped} dilewati. Total {formatRp(activeJob.expected_total)}</p>
            <div className="tabs" role="tablist">
              {([["periksa", "Periksa"], ["input", "Input"], ["rekon", "Rekonsiliasi"]] as const).map(([id, label]) => (
                <button key={id} type="button" role="tab" aria-selected={tab === id} onClick={() => setTab(id)}>
                  {label}{id === "periksa" && !!activeIssues?.length && ` (${activeIssues.length})`}
                </button>
              ))}
            </div>
          </div>

          {tab === "periksa" && (
            <>
              <section className="card">
                {preview?.duplicate_file_warning && <div className="alert alert-warn">File ini pernah diunggah sebelumnya.</div>}
                {preview && <div className={preview.has_errors ? "alert alert-err" : "alert alert-ok"}>{preview.status_label}</div>}
                <div className="two-col">
                  <div>
                    <h3 className="card-title">Ringkasan per Supplier</h3>
                    <div className="table-wrap">
                      <table>
                        <thead>
                          <tr>
                            <th>No</th>
                            <th>Supplier</th>
                            <th className="num">Baris</th>
                            <th className="num">Total amt</th>
                          </tr>
                        </thead>
                        <tbody>
                          {supP.slice.map((s, idx) => (
                            <tr key={s.sup_id}>
                              <td>{(supP.currentPage - 1) * 5 + idx + 1}</td>
                              <td className="mono">{s.sup_id}</td>
                              <td className="num">{s.count}</td>
                              <td className="num">{formatRp(s.total_amt)}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                    <Pagination
                      totalItems={supList.length}
                      pageSize={5}
                      currentPage={supP.currentPage}
                      onPageChange={setSupPage}
                    />
                  </div>

                  <div>
                    <h3 className="card-title">Ringkasan per Nominal</h3>
                    <div className="table-wrap">
                      <table>
                        <thead>
                          <tr>
                            <th>No</th>
                            <th className="num">Nominal (amt)</th>
                            <th className="num">Baris</th>
                            <th className="num">Total</th>
                          </tr>
                        </thead>
                        <tbody>
                          {nomP.slice.map((n, idx) => (
                            <tr key={n.amt}>
                              <td>{(nomP.currentPage - 1) * 5 + idx + 1}</td>
                              <td className="num">{formatRp(n.amt)}</td>
                              <td className="num">{n.count}</td>
                              <td className="num">{formatRp(n.total_amt)}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                    <Pagination
                      totalItems={nomList.length}
                      pageSize={5}
                      currentPage={nomP.currentPage}
                      onPageChange={setNomPage}
                    />
                  </div>
                </div>

                <div className="actions">
                  <button type="button" className="btn btn-primary" onClick={() => setTab("input")}>Lanjut ke input</button>
                </div>
              </section>
              {activeIssues !== null && (
                <section className="card">
                  <h3 className="card-title">
                    Daftar Masalah ({activeIssues.length})
                  </h3>
                  {activeIssues.length === 0 ? (
                    <p style={{ color: "var(--muted)", fontSize: "0.9rem" }}>
                      Tidak ada masalah yang terdeteksi.
                    </p>
                  ) : (
                    <>
                      <div className="table-wrap">
                        <table>
                          <thead>
                            <tr>
                              <th>Level</th>
                              <th>No</th>
                              <th>Baris File</th>
                              <th>Kolom</th>
                              <th>Pesan</th>
                            </tr>
                          </thead>
                          <tbody>
                            {issuesPaged.slice.map((iss, i) => (
                              <tr key={i}>
                                <td>
                                  <StatusText value={iss.level} />
                                </td>
                                <td>{iss.seq || "-"}</td>
                                <td>{iss.source_row || "-"}</td>
                                <td className="mono">{iss.field || "-"}</td>
                                <td style={{ whiteSpace: "normal" }}>{iss.message}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                      <Pagination
                        totalItems={activeIssues.length}
                        pageSize={10}
                        currentPage={issuesPaged.currentPage}
                        onPageChange={setIssuesPage}
                      />
                    </>
                  )}
                </section>
              )}


            </>
          )}

          {tab === "input" && (
            <section className="card">
              {checkNote && <div className="alert alert-ok">{checkNote}</div>}
              {hasErrors && <div className="alert alert-err">Input dikunci karena masih ada error di tab Periksa.</div>}
              {counts!.pending > 0 ? (
                <>
                  <BatchPicker value={batchN} limit={limit} disabled={runningBatch} onChange={setBatchN} />
                  <div className="field">
                    <label htmlFor="runOp">Nama operator</label>
                    <input id="runOp" maxLength={10} value={runOperator} disabled={runningBatch} onChange={(e) => setRunOperator(e.target.value)} />
                  </div>
                  <button type="button" className="btn btn-primary" disabled={runningBatch || hasErrors || !runOperator.trim() || n < 1 || n > limit} onClick={() => setConfirming(true)}>
                    Input {n || 0} baris (Batch #{activeJob.next_batch_no})
                  </button>
                </>
              ) : (
                <button type="button" className="btn btn-primary" onClick={() => setTab("rekon")}>Lanjut ke rekonsiliasi</button>
              )}
              {(runningBatch || progress.total > 0) && (
                <div role="status">
                  <div className="bar">
                    <div style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} />
                  </div>
                  <p>
                    {progress.total ? `${progress.done} dari ${progress.total} baris` : "Mengecek database..."}
                    {runningBatch && ", jangan tutup halaman."}
                  </p>
                </div>
              )}

              {lastRun && (
                <div style={{ marginTop: 16 }}>
                  <div className={lastRun.stopped_on_error ? "alert alert-err" : "alert alert-ok"}>
                    <strong>Batch #{lastRun.batch_no}:</strong> dieksekusi {lastRun.executed_n} · Done{" "}
                    {lastRun.ok_n} · Skipped {lastRun.skipped_n} · Failed {lastRun.failed_n}
                    {lastRun.stopped_on_error && (
                      <div style={{ marginTop: 4 }}>
                        Berhenti [{formatStatusLabel(lastRun.stop_error_type || "")}]: {lastRun.stop_reason}
                      </div>
                    )}
                  </div>

                  {lastRun.outcomes.length > 0 && (
                    <>
                      <div className="table-wrap">
                        <table>
                          <thead>
                            <tr>
                              <th>No</th>
                              <th>cha_id</th>
                              <th className="num">amt</th>
                              <th>Status</th>
                              <th>dcs_id</th>
                              <th className="num">@dpp</th>
                              <th className="num">@tax</th>
                              <th>Keterangan / @cErr</th>
                            </tr>
                          </thead>
                          <tbody>
                            {outcomesPaged.slice.map((o) => (
                              <tr key={o.seq}>
                                <td>{o.seq}</td>
                                <td className="mono">{o.cha_id}</td>
                                <td className="num">{formatRp(o.amt)}</td>
                                <td>
                                  <StatusText value={o.status} />
                                </td>
                                <td className="mono">{o.dcs_id || "-"}</td>
                                <td className="num mono">{o.dpp_out || "-"}</td>
                                <td className="num mono">{o.tax_out || "-"}</td>
                                <td style={{ whiteSpace: "normal" }}>{o.err_msg || "-"}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                      <Pagination
                        totalItems={lastRun.outcomes.length}
                        pageSize={10}
                        currentPage={outcomesPaged.currentPage}
                        onPageChange={setOutcomesPage}
                      />
                    </>
                  )}
                </div>
              )}

              {failed.length > 0 && (
                <div className="alert alert-err">
                  <strong>{failed.length} baris gagal</strong>
                  {failed.slice(0, 5).map((r) => <div key={r.id}>No {r.seq}, {r.cha_id}: {r.err_msg}</div>)}
                </div>
              )}
            </section>
          )}

          {tab === "rekon" && (
            <section className="card">
              <div className="actions">
                <button type="button" className="btn btn-primary" onClick={handleReconcile} disabled={loadingRec || runningBatch}>{loadingRec ? "Memeriksa..." : "Jalankan rekonsiliasi"}</button>
                <a className="btn btn-secondary" href={`/api/jobs/${activeJob.id}/report.xlsx`}>Unduh laporan Excel</a>
              </div>
              {reconciliation && verdict && (
                <>
                  <div className={`alert alert-${verdict[0]}`}><strong>{verdict[1]}</strong> Dicek {checkedAt}. {reconciliation.db_check_note}</div>
                  <details open={reconciliation.note_mismatches.length > 0}>
                    <summary>Nota (sl_dcs): {reconciliation.notes_matched} dari {reconciliation.notes_checked} cocok</summary>
                    {reconciliation.note_mismatches.length > 0 && (
                      <div className="alert alert-err">
                        <strong>Ketidakcocokan sl_dcs ({reconciliation.note_mismatches.length}):</strong>
                        <ul style={{ marginTop: 6, paddingLeft: 18 }}>
                          {recMismatchPaged.slice.map((m, i) => (
                            <li key={i}>
                              No {m.seq} ({m.dcs_id}): {m.reason}
                            </li>
                          ))}
                        </ul>
                        <Pagination
                          totalItems={reconciliation.note_mismatches.length}
                          pageSize={10}
                          currentPage={recMismatchPaged.currentPage}
                          onPageChange={setRecMismatchPage}
                        />
                      </div>
                    )}

                  </details>
                  <details open={badCars.length > 0}>
                    <summary>Unit (ms_sl_car): {badCars.length} bermasalah dari {reconciliation.car_checks.length}</summary>
                    {badCars.map((c) => <p key={c.cha_id}>{c.cha_id}: {c.found_in_db ? `selisih ${formatRp(c.diff)}` : "tidak ditemukan"}</p>)}
                  </details>
                  <details open={reconciliation.supplier_checks.some((c) => c.diff !== 0)}>
                    <summary>Saldo supplier (ms_sup)</summary>
                    <p>Transaksi lain pada supplier yang sama juga bisa menimbulkan selisih.</p>
                    {reconciliation.supplier_checks.length > 0 && (
                      <div style={{ marginBottom: 16 }}>
                        <h3 className="card-title">Saldo Supplier (ms_sup.amt_buy)</h3>
                        <div className="table-wrap">
                          <table>
                            <thead>
                              <tr>
                                <th>No</th>
                                <th>Supplier</th>
                                <th className="num">Saldo Awal</th>
                                <th className="num">DPP Done Job</th>
                                <th className="num">Perkiraan Akhir</th>
                                <th className="num">Saldo DB Sekarang</th>
                                <th className="num">Selisih</th>
                              </tr>
                            </thead>
                            <tbody>
                              {recSupPaged.slice.map((sc, idx) => (
                                <tr key={sc.sup_id}>
                                  <td>{(recSupPaged.currentPage - 1) * 10 + idx + 1}</td>
                                  <td className="mono">{sc.sup_id}</td>
                                  <td className="num">{formatRp(sc.saldo_awal)}</td>
                                  <td className="num">{formatRp(sc.done_dpp_total)}</td>
                                  <td className="num">{formatRp(sc.expected_saldo_akhir)}</td>
                                  <td className="num">{formatRp(sc.db_saldo_sekarang)}</td>
                                  <td className="num">{formatRp(sc.diff)}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                        <Pagination
                          totalItems={reconciliation.supplier_checks.length}
                          pageSize={10}
                          currentPage={recSupPaged.currentPage}
                          onPageChange={setRecSupPage}
                        />
                      </div>
                    )}


                  </details>
                </>
              )}
            </section>
          )}

          <button type="button" className="btn btn-secondary" onClick={() => setDetail(true)}>Lihat detail ({rows.length} baris)</button>

          {detail && (
            <Modal wide title="Daftar baris" onClose={() => setDetail(false)}>
              <div className="actions">
                {["", "pending", "done", "failed", "skipped"].map((st) => (
                  <button key={st || "all"} type="button" className={`btn btn-sm ${view === st ? "btn-primary" : "btn-secondary"}`} onClick={() => { setView(st); setRowsPage(1); }}>
                    {st ? formatStatusLabel(st) : "Semua"}
                  </button>
                ))}
                <input type="search" aria-label="Cari" placeholder="Cari No Rangka / dcs_id" value={query} onChange={(e) => { setQuery(e.target.value); setRowsPage(1); }} />
              </div>
              {loadingRows ? <p>Memuat baris...</p> : (<><div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>No</th>
                      <th>Status</th>
                      <th>dcs_id</th>
                      <th>Tanggal</th>
                      <th>Supplier</th>
                      <th>No Rangka</th>
                      <th className="num">amt</th>
                      <th>Batch / Op</th>
                      <th>Pesan / @cErr</th>
                    </tr>
                  </thead>
                  <tbody>
                    {shownPaged.slice.map((r) => (
                      <tr key={r.id}>
                        <td>{r.seq}</td>
                        <td>
                          <StatusText value={r.status} />
                        </td>
                        <td className="mono">{r.dcs_id || "-"}</td>
                        <td className="mono">{r.row?.tgl || "-"}</td>
                        <td className="mono">{r.sup_id}</td>
                        <td className="mono">{r.cha_id}</td>
                        <td className="num">{formatRp(r.amt)}</td>
                        <td className="mono">
                          {r.batch_no ? `#${r.batch_no} (${r.operator || "-"})` : "-"}
                        </td>
                        <td style={{ whiteSpace: "normal" }}>{r.err_msg || "-"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
                <Pagination
                  totalItems={shown.length}
                  pageSize={25}
                  currentPage={rowsPage}
                  onPageChange={setRowsPage}
                />
              </>)}
            </Modal>
          )}

          {confirming && (
            <Modal title="Konfirmasi input" onClose={() => setConfirming(false)}>
              <p>Input <strong>{n} baris</strong> ke <strong>{host} / {database}</strong> oleh operator <strong>{runOperator}</strong>?</p>
              <div className="actions">
                <button type="button" className="btn btn-primary" onClick={handleRunBatch}>Ya, input sekarang</button>
              </div>
            </Modal>
          )}
        </>
      )}
    </div>
  );
}
