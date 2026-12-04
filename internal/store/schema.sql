-- PRD v0.2 bagian 8: dua tabel saja; tidak ada tabel baru di produksi.

CREATE TABLE IF NOT EXISTS jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  file_name TEXT NOT NULL,
  file_hash TEXT NOT NULL,
  branch_profile TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'previewed', -- previewed | running | done
  per_ppn REAL NOT NULL DEFAULT 0,
  expected_rows INTEGER NOT NULL DEFAULT 0,
  expected_total INTEGER NOT NULL DEFAULT 0,
  saldo_awal_json TEXT,
  created_by TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX IF NOT EXISTS idx_jobs_hash ON jobs(file_hash);

CREATE TABLE IF NOT EXISTS job_rows (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id INTEGER NOT NULL REFERENCES jobs(id),
  seq INTEGER NOT NULL,
  cha_id TEXT NOT NULL,
  sup_id TEXT NOT NULL,
  sub_id INTEGER NOT NULL,
  amt INTEGER NOT NULL,
  canonical_json TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending', -- pending | running | done | failed | skipped
  dcs_id TEXT,
  dpp_out TEXT,
  tax_out TEXT,
  err_msg TEXT,
  batch_no INTEGER,
  operator TEXT,
  updated_at TEXT NOT NULL DEFAULT (datetime('now')),
  UNIQUE(job_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_job_rows_key ON job_rows(cha_id, sup_id, sub_id, amt);
CREATE INDEX IF NOT EXISTS idx_job_rows_status ON job_rows(job_id, status, seq);
