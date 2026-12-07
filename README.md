# Alat Input Massal Nota Debet IBS Sales

Versi 0.2 (R1 + R2) — Unggah CSV/XLSX, preview validasi & cek baca-saja, eksekusi batch kecil `InsertSlDcs`, rekonsiliasi saldo, dan ekspor laporan `.xlsx`.

## Prasyarat
- Go 1.22+
- Node.js 20+ & npm
- Akses ke **salinan database IBS** untuk pengujian wajib (A1–A9) sebelum dipakai di produksi

## Struktur Workspace
- `cmd/server` — HTTP server Go (API + menyajikan frontend statis dari `web/out`)
- `internal/config` — profil cabang dari `config.json` & pemuat `.env` opsional (password tidak masuk git/log/ekspor)
- `internal/importer` — parser `.csv` / `.xlsx` multi-sheet, alias kolom, normalisasi tanggal/nominal, validasi `InsertSlDcs`
- `internal/store` — SQLite (2 tabel: `jobs` dan `job_rows` sesuai PRD bagian 8)
- `internal/ibs` — antarmuka adapter IBS (`mysql.go` dengan `InsertSlDcs`, `GetId` preview, `GET_LOCK`, & rekonsiliasi; `fake.go` untuk uji)
- `internal/runner` — eksekusi batch `n` baris, pemulihan `running`, rekonsiliasi F-15, dan ekspor `.xlsx` F-16
- `internal/api` — endpoint HTTP R1 + R2 & log aplikasi append-only (`data/app.log`)
- `web/` — frontend Next.js + TypeScript (`output: 'export'` → `web/out`)
- `data/` — lokasi default `app.db` dan `app.log` (di-ignore git)

## Cara Menjalankan
1. Siapkan konfigurasi & password DB:
   ```powershell
   Copy-Item config.example.json config.json
   Copy-Item .env.example .env
   # Isi host/database/user di config.json dan password di .env (IBS_PASS_TANGERANG=...)
   ```
2. Build frontend statis:
   ```powershell
   cd web
   npm run build   # menghasilkan web/out
   cd ..
   ```
3. Jalankan unit test & server Go:
   ```powershell
   go test ./...
   go run ./cmd/server
   # Buka http://127.0.0.1:8080
   ```
