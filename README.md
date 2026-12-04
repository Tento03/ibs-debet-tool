# Alat Input Massal Nota Debet IBS Sales

Versi 0.2 (disederhanakan) — Setup workspace awal sesuai PRD v0.2. Belum ada penulisan ke database produksi IBS.

## Prasyarat
- Go 1.22+
- Node.js 20+ & npm
- Akses baca-saja ke salinan database IBS (untuk pengujian wajib sebelum produksi)

## Struktur Workspace
- `cmd/server` — HTTP server Go (API + menyajikan frontend statis dari `web/out`)
- `internal/config` — profil cabang dari JSON; password DB dibaca dari environment variable
- `internal/store` — SQLite (2 tabel: `jobs` dan `job_rows` sesuai PRD bagian 8)
- `internal/ibs` — antarmuka adapter IBS (`mysql.go` stub menunggu struktur `sl_dcs` & `InsertSlDcs`, `fake.go` untuk uji)
- `web/` — frontend Next.js + TypeScript (`output: 'export'` → `web/out`)
- `data/` — lokasi default `app.db` dan log aplikasi append-only (di-ignore git)

## Cara Menjalankan
1. Siapkan konfigurasi & environment:
   ```powershell
   Copy-Item config.example.json config.json
   Copy-Item .env.example .env
   # Edit config.json sesuai host/database/user cabang, lalu set password di environment:
   $env:IBS_PASS_TANGERANG="isi_password"
   ```
2. Build frontend statis:
   ```powershell
   cd web
   npm run build   # menghasilkan web/out
   cd ..
   ```
3. Jalankan test & server Go:
   ```powershell
   go test ./...
   go run ./cmd/server
   # Buka http://127.0.0.1:8080 (atau cek /api/health)
   ```

## Catatan Tahap Berikutnya
- `internal/ibs/mysql.go` masih stub (`ErrNotImplemented`) sampai struktur `sl_dcs`, counter `GetId`, dan `SHOW CREATE PROCEDURE InsertSlDcs` diverifikasi di salinan database.
