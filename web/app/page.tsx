"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";

type Branch = {
  name: string;
  label: string;
  host: string;
  database: string;
  dcs_prefix: string;
  sub_id: number;
  per_ppn: number;
  allowed_suppliers: string[];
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

function statusBadgeClass(status: string): string {
  switch (status) {
    case "done":
      return "badge badge-ok";
    case "failed":
      return "badge badge-err";
    case "skipped":
    case "running":
      return "badge badge-warn";
    default:
      return "badge badge-neutral";
  }
}

export default function Home() {
  const [branches, setBranches] = useState<Branch[]>([]);
  const [recentJobs, setRecentJobs] = useState<JobSummary[]>([]);
  const [maxBatch, setMaxBatch] = useState(100);
  const [selectedBranch, setSelectedBranch] = useState("");
  const [operator, setOperator] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const [activeJob, setActiveJob] = useState<JobSummary | null>(null);
  const [activeBranchMeta, setActiveBranchMeta] = useState<PreviewResponse["branch"] | null>(null);
  const [preview, setPreview] = useState<PreviewResponse | null>(null);
  const [rows, setRows] = useState<JobRow[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [showAllRows, setShowAllRows] = useState(false);
  const [loadingRows, setLoadingRows] = useState(false);

  const [batchN, setBatchN] = useState(5);
  const [runOperator, setRunOperator] = useState("");
  const [runningBatch, setRunningBatch] = useState(false);
  const [lastRun, setLastRun] = useState<RunResult | null>(null);

  const [reconciliation, setReconciliation] = useState<ReconciliationReport | null>(null);
  const [loadingRec, setLoadingRec] = useState(false);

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
      }
    } finally {
      setLoadingRows(false);
    }
  }, []);

  useEffect(() => {
    fetch("/api/branches")
      .then(async (res) => {
        if (!res.ok) throw new Error("Gagal memuat daftar cabang");
        return (await res.json()) as Branch[];
      })
      .then((data) => {
        setBranches(data);
        if (data.length > 0) {
          setSelectedBranch(data[0].name);
        }
      })
      .catch((err) => {
        setErrorMsg(err instanceof Error ? err.message : "Gagal memuat cabang");
      });
    void loadRecentJobs();
  }, [loadRecentJobs]);

  async function openExistingJob(jobID: number) {
    setErrorMsg(null);
    setPreview(null);
    setLastRun(null);
    setReconciliation(null);
    setStatusFilter("");
    setShowAllRows(false);
    try {
      const res = await fetch(`/api/jobs/${jobID}`);
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(data?.error?.message || "Gagal membuka job");
        return;
      }
      const job = data.job as JobSummary;
      setActiveJob(job);
      setActiveBranchMeta(data.branch || null);
      setRunOperator(job.created_by);
      await loadJobRows(job.id, "");
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal membuka job");
    }
  }

  async function handleUpload(e: FormEvent) {
    e.preventDefault();
    setErrorMsg(null);

    if (!selectedBranch) {
      setErrorMsg("Pilih cabang terlebih dahulu.");
      return;
    }
    if (!operator.trim()) {
      setErrorMsg("Nama operator wajib diisi (maks 10 karakter).");
      return;
    }
    if (!file) {
      setErrorMsg("Pilih file .csv atau .xlsx terlebih dahulu.");
      return;
    }

    const form = new FormData();
    form.append("branch", selectedBranch);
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
      setActiveBranchMeta(p.branch);
      setRunOperator(p.created_by);
      setLastRun(null);
      setReconciliation(null);
      setStatusFilter("");
      setShowAllRows(false);

      const jobRes = await fetch(`/api/jobs/${p.job_id}`);
      if (jobRes.ok) {
        const jobJson = await jobRes.json();
        setActiveJob(jobJson.job);
      }
      await loadJobRows(p.job_id, "");
      await loadRecentJobs();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Terjadi kesalahan jaringan");
    } finally {
      setSubmitting(false);
    }
  }

  async function handleRunBatch(e: FormEvent) {
    e.preventDefault();
    if (!activeJob) return;
    setErrorMsg(null);
    setRunningBatch(true);
    try {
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
      if (runOut.job) {
        setActiveJob(runOut.job);
      }
      await loadJobRows(activeJob.id, statusFilter);
      await loadRecentJobs();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Terjadi kesalahan jaringan saat eksekusi");
    } finally {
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
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Gagal memuat rekonsiliasi");
    } finally {
      setLoadingRec(false);
    }
  }

  function resetToUpload() {
    setActiveJob(null);
    setActiveBranchMeta(null);
    setPreview(null);
    setRows([]);
    setLastRun(null);
    setReconciliation(null);
    setFile(null);
    setErrorMsg(null);
    void loadRecentJobs();
  }

  const activeBranch = branches.find((b) => b.name === selectedBranch);
  const displayedRows = showAllRows ? rows : rows.slice(0, 200);

  return (
    <div className="container">
      <header className="header">
        <h1>Alat Input Massal Nota Debet IBS Sales</h1>
        <p>PRD v0.2 — Unggah, Preview, Eksekusi Batch Bertahap (InsertSlDcs), &amp; Rekonsiliasi</p>
      </header>

      {errorMsg && <div className="alert alert-err">{errorMsg}</div>}

      {!activeJob ? (
        <>
          <section className="card">
            <h2 className="card-title">1. Unggah File CSV / Excel</h2>
            <form onSubmit={handleUpload}>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="branch">Cabang / Profil</label>
                  <select
                    id="branch"
                    value={selectedBranch}
                    onChange={(e) => setSelectedBranch(e.target.value)}
                  >
                    {branches.map((b) => (
                      <option key={b.name} value={b.name}>
                        {b.label || b.name} ({b.database})
                      </option>
                    ))}
                  </select>
                  {activeBranch && (
                    <small>
                      Host: {activeBranch.host} · sub_id: {activeBranch.sub_id} · per_ppn:{" "}
                      {activeBranch.per_ppn}% · prefix: {activeBranch.dcs_prefix}
                    </small>
                  )}
                </div>

                <div className="field">
                  <label htmlFor="operator">Nama Operator (create_by)</label>
                  <input
                    id="operator"
                    type="text"
                    maxLength={10}
                    value={operator}
                    onChange={(e) => setOperator(e.target.value)}
                    placeholder="mis. budi (maks 10 huruf)"
                    required
                  />
                  <small>{operator.trim().length}/10 karakter</small>
                </div>

                <div className="field">
                  <label htmlFor="file">File Sumber (.csv / .xlsx)</label>
                  <input
                    id="file"
                    type="file"
                    accept=".csv,.xlsx"
                    onChange={(e) => setFile(e.target.files?.[0] || null)}
                    required
                  />
                  <small>Header terdeteksi otomatis sesuai profil cabang.</small>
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
              <h2 className="card-title">Riwayat Job di SQLite ({recentJobs.length})</h2>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Job</th>
                      <th>File</th>
                      <th>Cabang</th>
                      <th>Status</th>
                      <th className="num">Done / Pending / Failed / Skipped</th>
                      <th className="num">Total</th>
                      <th>Aksi</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentJobs.map((j) => (
                      <tr key={j.id}>
                        <td className="mono">#{j.id}</td>
                        <td>{j.file_name}</td>
                        <td className="mono">{j.branch_profile}</td>
                        <td>
                          <span className={statusBadgeClass(j.status)}>{j.status}</span>
                        </td>
                        <td className="num mono">
                          {j.counts.done} / {j.counts.pending} / {j.counts.failed} / {j.counts.skipped}
                        </td>
                        <td className="num">{formatRp(j.expected_total)}</td>
                        <td>
                          <button
                            className="btn btn-secondary"
                            style={{ padding: "5px 10px", fontSize: "0.82rem" }}
                            type="button"
                            onClick={() => openExistingJob(j.id)}
                          >
                            Buka
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}
        </>
      ) : (
        <>
          <section className="card">
            <div className="actions" style={{ justifyContent: "space-between", marginBottom: 14 }}>
              <h2 className="card-title" style={{ marginBottom: 0 }}>
                2. Job #{activeJob.id} — {activeJob.file_name}
              </h2>
              <button className="btn btn-secondary" type="button" onClick={resetToUpload}>
                Kembali / Unggah File Lain
              </button>
            </div>

            <div className="target-banner">
              <strong>
                Target: {activeBranchMeta?.label || activeJob.branch_profile} / host{" "}
                {activeBranchMeta?.host || "-"} / database {activeBranchMeta?.database || "-"}
              </strong>
              <span>
                {activeJob.expected_rows} baris · total {formatRp(activeJob.expected_total)} · per_ppn{" "}
                {activeJob.per_ppn}% · operator awal: {activeJob.created_by} · status job:{" "}
                <b>{activeJob.status}</b>
              </span>
              {preview?.db_profile && (
                <span style={{ display: "block", marginTop: 4 }}>
                  DB terdeteksi: host <code className="mono">{preview.db_profile.host}</code> · DB{" "}
                  <code className="mono">{preview.db_profile.database}</code> · calon dcs_id
                  berikutnya:{" "}
                  <code className="mono">{preview.db_profile.next_dcs_id || "(belum terbaca)"}</code>
                </span>
              )}
            </div>

            {preview && (
              <>
                <div className={preview.has_errors ? "alert alert-err" : "alert alert-ok"}>
                  <strong>Status pengecekan alat:</strong> {preview.status_label}{" "}
                  <span style={{ fontWeight: 400 }}>
                    (catatan: label ini menandakan hasil validasi alat, bukan penerimaan prosedur{" "}
                    <code>InsertSlDcs</code>)
                  </span>
                </div>

                {preview.duplicate_file_warning && (
                  <div className="alert alert-warn">
                    <strong>Peringatan file pernah diunggah:</strong> file dengan hash{" "}
                    <span className="mono">{preview.file_hash.slice(0, 12)}…</span> sudah tercatat
                    sebelumnya pada job #{preview.previous_job_ids?.join(", #")}.
                  </div>
                )}
              </>
            )}

            <div className="stats-grid">
              <div className="stat-box">
                <div className="label">Pending</div>
                <div className="value">{activeJob.counts.pending}</div>
              </div>
              <div className="stat-box">
                <div className="label">Done</div>
                <div className="value" style={{ color: "var(--ok-text)" }}>
                  {activeJob.counts.done}
                </div>
              </div>
              <div className="stat-box">
                <div className="label">Failed</div>
                <div className="value" style={{ color: "var(--err-text)" }}>
                  {activeJob.counts.failed}
                </div>
              </div>
              <div className="stat-box">
                <div className="label">Skipped</div>
                <div className="value" style={{ color: "var(--warn-text)" }}>
                  {activeJob.counts.skipped}
                </div>
              </div>
              <div className="stat-box">
                <div className="label">Running</div>
                <div className="value">{activeJob.counts.running}</div>
              </div>
            </div>

            {preview && (
              <div className="two-col">
                <div>
                  <h3 className="card-title">Ringkasan per Supplier</h3>
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Supplier</th>
                          <th className="num">Baris</th>
                          <th className="num">Total amt</th>
                        </tr>
                      </thead>
                      <tbody>
                        {preview.supplier_summary.map((s) => (
                          <tr key={s.sup_id}>
                            <td className="mono">{s.sup_id}</td>
                            <td className="num">{s.count}</td>
                            <td className="num">{formatRp(s.total_amt)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>

                <div>
                  <h3 className="card-title">Ringkasan per Nominal</h3>
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th className="num">Nominal (amt)</th>
                          <th className="num">Baris</th>
                          <th className="num">Total</th>
                        </tr>
                      </thead>
                      <tbody>
                        {preview.nominal_summary.map((n) => (
                          <tr key={n.amt}>
                            <td className="num">{formatRp(n.amt)}</td>
                            <td className="num">{n.count}</td>
                            <td className="num">{formatRp(n.total_amt)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>
              </div>
            )}
          </section>

          {preview && (
            <section className="card">
              <h3 className="card-title">
                Daftar Masalah Preview ({preview.issues ? preview.issues.length : 0})
              </h3>
              {!preview.issues || preview.issues.length === 0 ? (
                <p style={{ color: "var(--muted)", fontSize: "0.9rem" }}>
                  Tidak ada masalah yang terdeteksi saat preview.
                </p>
              ) : (
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Level</th>
                        <th>Seq</th>
                        <th>Baris File</th>
                        <th>Kolom</th>
                        <th>Pesan</th>
                      </tr>
                    </thead>
                    <tbody>
                      {preview.issues.map((iss, i) => (
                        <tr key={i}>
                          <td>
                            <span
                              className={`badge ${
                                iss.level === "error" ? "badge-err" : "badge-warn"
                              }`}
                            >
                              {iss.level}
                            </span>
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
              )}
            </section>
          )}

          <section className="card">
            <h2 className="card-title">3. Eksekusi Batch (InsertSlDcs)</h2>
            <form onSubmit={handleRunBatch}>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="batchN">Jumlah baris per batch (n)</label>
                  <input
                    id="batchN"
                    type="number"
                    min={1}
                    max={maxBatch}
                    value={batchN}
                    onChange={(e) => setBatchN(Number(e.target.value))}
                    required
                  />
                  <small>
                    Maks {maxBatch} baris/klik. Batch pertama disarankan 5–10 baris lalu cek di ERP.
                  </small>
                </div>
                <div className="field">
                  <label htmlFor="runOp">Operator sesi (create_by)</label>
                  <input
                    id="runOp"
                    type="text"
                    maxLength={10}
                    value={runOperator}
                    onChange={(e) => setRunOperator(e.target.value)}
                    required
                  />
                  <small>{runOperator.trim().length}/10 karakter</small>
                </div>
              </div>
              <div className="actions">
                <button
                  className="btn btn-primary"
                  type="submit"
                  disabled={runningBatch || activeJob.counts.pending === 0}
                >
                  {runningBatch
                    ? "Menjalankan Batch..."
                    : activeJob.counts.pending === 0
                    ? "Tidak ada baris pending"
                    : `Input ${batchN} baris berikutnya (Batch #${activeJob.next_batch_no})`}
                </button>
              </div>
            </form>

            {lastRun && (
              <div style={{ marginTop: 16 }}>
                <div className={lastRun.stopped_on_error ? "alert alert-err" : "alert alert-ok"}>
                  <strong>Batch #{lastRun.batch_no}:</strong> dieksekusi {lastRun.executed_n} · done{" "}
                  {lastRun.ok_n} · skipped {lastRun.skipped_n} · failed {lastRun.failed_n}
                  {lastRun.stopped_on_error && (
                    <div style={{ marginTop: 4 }}>
                      Berhenti [{lastRun.stop_error_type}]: {lastRun.stop_reason}
                    </div>
                  )}
                </div>

                {lastRun.outcomes.length > 0 && (
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>Seq</th>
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
                        {lastRun.outcomes.map((o) => (
                          <tr key={o.seq}>
                            <td>{o.seq}</td>
                            <td className="mono">{o.cha_id}</td>
                            <td className="num">{formatRp(o.amt)}</td>
                            <td>
                              <span className={statusBadgeClass(o.status)}>{o.status}</span>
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
                )}
              </div>
            )}
          </section>

          <section className="card">
            <div className="actions" style={{ justifyContent: "space-between", marginBottom: 14 }}>
              <h2 className="card-title" style={{ marginBottom: 0 }}>
                4. Laporan &amp; Rekonsiliasi
              </h2>
              <div className="actions">
                <button
                  className="btn btn-secondary"
                  type="button"
                  onClick={handleReconcile}
                  disabled={loadingRec}
                >
                  {loadingRec ? "Memeriksa DB..." : "Jalankan Rekonsiliasi (SELECT)"}
                </button>
                <a
                  className="btn btn-primary"
                  href={`/api/jobs/${activeJob.id}/report.xlsx`}
                  style={{ textDecoration: "none" }}
                >
                  Unduh Laporan Excel (.xlsx)
                </a>
              </div>
            </div>

            {reconciliation && (
              <div>
                {reconciliation.db_check_note && (
                  <div className="alert alert-warn">{reconciliation.db_check_note}</div>
                )}
                <div className="stats-grid">
                  <div className="stat-box">
                    <div className="label">File vs Done</div>
                    <div className="value">
                      {reconciliation.done_rows}/{reconciliation.expected_rows} (
                      {reconciliation.file_done_match ? "Cocok" : "Belum penuh"})
                    </div>
                  </div>
                  <div className="stat-box">
                    <div className="label">Total Done</div>
                    <div className="value">{formatRp(reconciliation.done_total_amt)}</div>
                  </div>
                  <div className="stat-box">
                    <div className="label">Nota sl_dcs Cocok</div>
                    <div className="value">
                      {reconciliation.notes_matched}/{reconciliation.notes_checked}
                    </div>
                  </div>
                  <div className="stat-box">
                    <div className="label">Unit ms_sl_car Dicek</div>
                    <div className="value">{reconciliation.car_checks.length}</div>
                  </div>
                </div>

                {reconciliation.supplier_checks.length > 0 && (
                  <div style={{ marginBottom: 16 }}>
                    <h3 className="card-title">Saldo Supplier (ms_sup.amt_buy)</h3>
                    <div className="table-wrap">
                      <table>
                        <thead>
                          <tr>
                            <th>Supplier</th>
                            <th className="num">Saldo Awal</th>
                            <th className="num">DPP Done Job</th>
                            <th className="num">Perkiraan Akhir</th>
                            <th className="num">Saldo DB Sekarang</th>
                            <th className="num">Selisih</th>
                          </tr>
                        </thead>
                        <tbody>
                          {reconciliation.supplier_checks.map((sc) => (
                            <tr key={sc.sup_id}>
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
                  </div>
                )}

                {reconciliation.note_mismatches.length > 0 && (
                  <div className="alert alert-err">
                    <strong>Ketidakcocokan sl_dcs ({reconciliation.note_mismatches.length}):</strong>
                    <ul style={{ marginTop: 6, paddingLeft: 18 }}>
                      {reconciliation.note_mismatches.map((m, i) => (
                        <li key={i}>
                          Seq {m.seq} ({m.dcs_id}): {m.reason}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            )}
          </section>

          <section className="card">
            <div className="actions" style={{ justifyContent: "space-between", marginBottom: 12 }}>
              <h3 className="card-title" style={{ marginBottom: 0 }}>
                Daftar Baris SQLite ({rows.length} baris)
              </h3>
              <div className="actions">
                {["", "pending", "done", "failed", "skipped"].map((st) => (
                  <button
                    key={st || "all"}
                    type="button"
                    className={`btn ${statusFilter === st ? "btn-primary" : "btn-secondary"}`}
                    style={{ padding: "6px 10px", fontSize: "0.8rem" }}
                    onClick={() => {
                      setStatusFilter(st);
                      setShowAllRows(false);
                      void loadJobRows(activeJob.id, st);
                    }}
                  >
                    {st || "Semua"}
                  </button>
                ))}
              </div>
            </div>

            {loadingRows ? (
              <p>Memuat baris...</p>
            ) : (
              <>
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Seq</th>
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
                      {displayedRows.map((r) => (
                        <tr key={r.id}>
                          <td>{r.seq}</td>
                          <td>
                            <span className={statusBadgeClass(r.status)}>{r.status}</span>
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
                {rows.length > 200 && !showAllRows && (
                  <div style={{ marginTop: 12 }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => setShowAllRows(true)}
                    >
                      Tampilkan semua {rows.length} baris
                    </button>
                  </div>
                )}
              </>
            )}
          </section>
        </>
      )}
    </div>
  );
}
