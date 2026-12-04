"use client";

import { FormEvent, useEffect, useState } from "react";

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

type PreviewResponse = {
  job_id: number;
  file_name: string;
  file_hash: string;
  created_by: string;
  duplicate_file_warning: boolean;
  previous_job_ids?: number[];
  status_label: string;
  db_check_status: string;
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
  row: {
    tgl: string;
    sub_id2: number;
    sub_id3: number;
    per_ppn: number;
    remark: string;
  };
};

function formatRp(n: number): string {
  return "Rp " + new Intl.NumberFormat("id-ID").format(n);
}

export default function Home() {
  const [branches, setBranches] = useState<Branch[]>([]);
  const [selectedBranch, setSelectedBranch] = useState("");
  const [operator, setOperator] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const [preview, setPreview] = useState<PreviewResponse | null>(null);
  const [rows, setRows] = useState<JobRow[]>([]);
  const [loadingRows, setLoadingRows] = useState(false);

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
  }, []);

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

      setLoadingRows(true);
      const rowsRes = await fetch(`/api/jobs/${p.job_id}/rows`);
      if (rowsRes.ok) {
        const rowsJson = await rowsRes.json();
        setRows(rowsJson.rows || []);
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Terjadi kesalahan jaringan");
    } finally {
      setSubmitting(false);
      setLoadingRows(false);
    }
  }

  function resetToUpload() {
    setPreview(null);
    setRows([]);
    setFile(null);
    setErrorMsg(null);
  }

  const activeBranch = branches.find((b) => b.name === selectedBranch);

  return (
    <div className="container">
      <header className="header">
        <h1>Alat Input Massal Nota Debet IBS Sales</h1>
        <p>R1 — Unggah &amp; Preview (hanya baca, belum ada penulisan ke database IBS)</p>
      </header>

      {errorMsg && <div className="alert alert-err">{errorMsg}</div>}

      {!preview ? (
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
      ) : (
        <>
          <section className="card">
            <div className="actions" style={{ justifyContent: "space-between", marginBottom: 14 }}>
              <h2 className="card-title" style={{ marginBottom: 0 }}>
                2. Preview Job #{preview.job_id} — {preview.file_name}
              </h2>
              <button className="btn btn-secondary" type="button" onClick={resetToUpload}>
                Unggah File Lain
              </button>
            </div>

            <div className="target-banner">
              <strong>
                Menulis ke cabang {preview.branch.label || preview.branch.name} / host{" "}
                {preview.branch.host} / database {preview.branch.database}
              </strong>
              <span>
                {preview.expected_rows} baris · total {formatRp(preview.expected_total)} · per_ppn{" "}
                {preview.branch.per_ppn}% · operator: {preview.created_by}
              </span>
            </div>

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

            <div className="stats-grid">
              <div className="stat-box">
                <div className="label">Jumlah Baris</div>
                <div className="value">{preview.expected_rows}</div>
              </div>
              <div className="stat-box">
                <div className="label">Total Nominal (amt)</div>
                <div className="value">{formatRp(preview.expected_total)}</div>
              </div>
              <div className="stat-box">
                <div className="label">per_ppn Profil</div>
                <div className="value">{preview.branch.per_ppn}%</div>
              </div>
              <div className="stat-box">
                <div className="label">Cek Baca-Saja DB IBS</div>
                <div className="value" style={{ fontSize: "0.95rem" }}>
                  {preview.db_check_status}
                </div>
              </div>
            </div>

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
          </section>

          <section className="card">
            <h3 className="card-title">
              Daftar Masalah ({preview.issues ? preview.issues.length : 0})
            </h3>
            {!preview.issues || preview.issues.length === 0 ? (
              <p style={{ color: "var(--muted)", fontSize: "0.9rem" }}>
                Tidak ada masalah yang terdeteksi.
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

          <section className="card">
            <h3 className="card-title">
              Data Baris Tersimpan di SQLite ({rows.length} baris berstatus pending)
            </h3>
            {loadingRows ? (
              <p>Memuat baris...</p>
            ) : (
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>Seq</th>
                      <th>Tanggal</th>
                      <th>Supplier</th>
                      <th>sub_id</th>
                      <th>No Rangka (cha_id)</th>
                      <th className="num">amt</th>
                      <th className="num">per_ppn</th>
                      <th>Keterangan</th>
                      <th>Status</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r) => (
                      <tr key={r.id}>
                        <td>{r.seq}</td>
                        <td className="mono">{r.row?.tgl || "-"}</td>
                        <td className="mono">{r.sup_id}</td>
                        <td>{r.sub_id}</td>
                        <td className="mono">{r.cha_id}</td>
                        <td className="num">{formatRp(r.amt)}</td>
                        <td className="num">{r.row?.per_ppn ?? 0}%</td>
                        <td>{r.row?.remark || "-"}</td>
                        <td>
                          <span className="badge badge-neutral">{r.status}</span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      )}
    </div>
  );
}
