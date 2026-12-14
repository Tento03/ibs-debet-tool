import pathlib, shutil
d = pathlib.Path("src/app" if pathlib.Path("src/app/page.tsx").exists() else "app")
s = (d/"page.tsx").read_text(encoding="utf-8")
css = (d/"globals.css").read_text(encoding="utf-8")
assert 'from "./ui"' not in s, "Skrip sudah pernah dijalankan"
def cut(a,b,t=None):
    t=s if t is None else t
    i=t.index(a); return t[i:t.index(b,i)]
def rep(a,b):
    global s
    assert a in s,a; s=s.replace(a,b,1)

two=cut('<div className="two-col">','          </section>').rstrip()
two=two[:two.rindex(')}')].replace('preview.supplier_summary','supList').replace('preview.nominal_summary','nomList')
issues=cut('{activeIssues !== null && (','<section className="card">\n            <h2 className="card-title">3.')
outc=cut('{lastRun && (\n              <div','          </section>')
saldo=cut('{reconciliation.supplier_checks.length > 0 && (','{reconciliation.note_mismatches.length > 0 && (')
mism=cut('{reconciliation.note_mismatches.length > 0 && (','              </div>\n            )}\n          </section>')
tail=s[s.index('Daftar Baris SQLite'):]
table=cut('<div className="table-wrap">','          </section>',tail).rstrip()
table=table[:table.rindex('</>')].replace('totalItems={rows.length}','totalItems={shown.length}')

rep('useEffect, useState } from "react";','useEffect, useState } from "react";\nimport { BatchPicker, Modal, Tab } from "./ui";')
rep('  const loadRecentJobs','''  const [tab, setTab] = useState<Tab>("periksa");
  const [confirming, setConfirming] = useState(false);
  const [detail, setDetail] = useState(false);
  const [query, setQuery] = useState("");
  const [view, setView] = useState("");
  const [progress, setProgress] = useState(0);
  const [checkedAt, setCheckedAt] = useState("");
  const [stale, setStale] = useState(false);

  useEffect(() => {
    if (!runningBatch) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [runningBatch]);

  const loadRecentJobs''')
rep('      setActiveJob(job);\n','''      setActiveJob(job);
      const c = job.counts;
      setTab(c.done + c.failed + c.skipped === 0 ? "periksa" : c.pending > 0 ? "input" : "rekon");
      setStale(false);
''')
rep('      setPreview(p);\n','      setPreview(p);\n      setTab("periksa");\n      setStale(false);\n')
# cek DB otomatis + progres
rep('''  async function handleRunBatch(e: FormEvent) {
    e.preventDefault();
    if''','''  async function handleRunBatch() {
    setConfirming(false);
    if''')
a=s.index('    setRunningBatch(true);'); b=s.index('      const res = await fetch(`/api/jobs/${activeJob.id}/run`',a)
s=s[:a]+'''    setRunningBatch(true);
    setProgress(0);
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
        const r = await fetch(`/api/jobs/${activeJob.id}`).catch(() => null);
        if (!r?.ok) return;
        const c: StatusCounts = (await r.json()).job.counts;
        setProgress(c.done + c.failed + c.skipped - before.done - before.failed - before.skipped);
      }, 1000);
'''+s[b:]
rep('      setLastRun(runOut);\n','      setLastRun(runOut);\n      if (reconciliation) setStale(true);\n')
rep('    } finally {\n      setRunningBatch(false);','    } finally {\n      window.clearInterval(timer);\n      setRunningBatch(false);')
rep('      setRecSupPage(1);\n','      setRecSupPage(1);\n      setStale(false);\n      setCheckedAt(new Date().toLocaleString("id-ID"));\n')
rep('    setCheckingDB(true);\n','')
rep('      await loadRecentJobs();\n    } catch (err) {\n      setErrorMsg(err instanceof Error ? err.message : "Gagal mengecek DB");\n    } finally {\n      setCheckingDB(false);\n    }','      await loadRecentJobs();\n      return data;\n    } catch (err) {\n      setErrorMsg(err instanceof Error ? err.message : "Gagal mengecek DB");\n    }')
s=s.replace('  const [checkingDB, setCheckingDB] = useState(false);\n','')
rep('  return (\n    <div className="container">','''  const group = (key: (r: JobRow) => string) => {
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
    <div className="container">''')
s=s.replace('paginateItems(preview?.supplier_summary || [], supPage, 5)','null').replace('  const supPaged = null;\n','')
for line in ['  const supPaged','  const nomPaged','  const rowsPaged']:
    i=s.find(line)
    if i>=0: s=s[:i]+s[s.index('\n',i)+1:]
two=two.replace('supPaged','supP').replace('nomPaged','nomP')
table=table.replace('rowsPaged','shownPaged')
rep('{j.counts.done} / {j.counts.pending} / {j.counts.failed} / {j.counts.skipped}','{j.counts.done} dari {j.counts.total}{j.counts.failed > 0 && `, ${j.counts.failed} gagal`}')
rep('Done / Pending / Failed / Skipped</th>','Progres</th>')

body=''') : (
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
                '''+two+'''
                <div className="actions">
                  <button type="button" className="btn btn-primary" onClick={() => setTab("input")}>Lanjut ke input</button>
                </div>
              </section>
              '''+issues+'''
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
              {runningBatch && (
                <div role="status">
                  <progress max={n} value={progress || undefined} />
                  <p>{progress ? `${Math.min(progress, n)} dari ${n} baris` : `Memproses ${n} baris`}, jangan tutup halaman.</p>
                </div>
              )}
              '''+outc+'''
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
                    '''+mism+'''
                  </details>
                  <details open={badCars.length > 0}>
                    <summary>Unit (ms_sl_car): {badCars.length} bermasalah dari {reconciliation.car_checks.length}</summary>
                    {badCars.map((c) => <p key={c.cha_id}>{c.cha_id}: {c.found_in_db ? `selisih ${formatRp(c.diff)}` : "tidak ditemukan"}</p>)}
                  </details>
                  <details open={reconciliation.supplier_checks.some((c) => c.diff !== 0)}>
                    <summary>Saldo supplier (ms_sup)</summary>
                    <p>Transaksi lain pada supplier yang sama juga bisa menimbulkan selisih.</p>
                    '''+saldo+'''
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
              {loadingRows ? <p>Memuat baris...</p> : (<>'''+table+'''</>)}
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
'''
s=s[:s.index(') : (\n        <>\n          <section className="card">\n            <div className="card-header">\n              <h2 className="card-title">\n                2.')]+body

for a,b in [('#f1f5f9','#f4f6f8'),('#0f172a','#17202a'),('#64748b','#5b6775'),('#1d4ed8','#1f4e8c'),('#1e40af','#173c6d')]:
    css=css.replace(a,b)
css=css.replace('"Inter"','var(--font-sans)').replace('ui-monospace,','var(--font-mono), ui-monospace,')
css+='''
.job-head { position: sticky; top: 0; z-index: 5; }
progress { width: 100%; height: 10px; accent-color: var(--primary); }
.tabs { display: flex; gap: 4px; margin-top: 12px; }
.tabs button { background: none; border: 0; border-bottom: 3px solid transparent; padding: 8px 14px; font: inherit; cursor: pointer; }
.tabs button[aria-selected="true"] { border-color: var(--primary); font-weight: 600; }
.picker { display: grid; grid-template-columns: repeat(3, 1fr); gap: 10px; max-width: 420px; margin: 10px 0 14px; }
.picker button { padding: 16px; border: 1px solid var(--border-strong); border-radius: 10px; background: var(--card); font: 600 1rem var(--font-sans); cursor: pointer; }
.picker button[aria-pressed="true"] { border-color: var(--primary); background: var(--primary); color: #fff; }
.field { max-width: 420px; margin-bottom: 12px; }
.modal { margin: auto; width: min(480px, 94vw); padding: 22px; border: 0; border-radius: 12px; }
.modal-wide { width: min(1100px, 96vw); }
.modal::backdrop { background: rgba(23, 32, 42, 0.5); }
.modal .actions { margin: 12px 0; }
details { margin-bottom: 12px; }
summary { cursor: pointer; font-weight: 600; padding: 8px 0; }
'''
for name, text in (("page.tsx", s), ("globals.css", css)):
    shutil.copy(d/name, d/(name + ".bak"))
    (d/name).write_text(text, encoding="utf-8")
print("Selesai. Cadangan tersimpan sebagai .bak")