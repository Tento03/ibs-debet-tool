package ibs

import (
	"context"
	"database/sql"
	"fmt"

	"ibs-debet-tool/internal/config"

	"github.com/go-sql-driver/mysql"
)

type MySQL struct {
	db *sql.DB
	b  config.Branch
}

// Open memakai SATU koneksi per job (F-09): variabel sesi @id, @dpp, dst.
// hanya valid dalam koneksi yang sama.
func Open(b config.Branch) (*MySQL, error) {
	cfg := mysql.NewConfig()
	cfg.User = b.User
	cfg.Passwd = b.Password()
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", b.Host, b.Port)
	cfg.DBName = b.Database
	cfg.ParseTime = false
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return &MySQL{db: db, b: b}, nil
}

func (m *MySQL) Close() error { return m.db.Close() }

func (m *MySQL) CheckProfile(ctx context.Context) (ProfileInfo, error) {
	var host, dbname string
	if err := m.db.QueryRowContext(ctx, `SELECT @@hostname, DATABASE()`).Scan(&host, &dbname); err != nil {
		return ProfileInfo{}, err
	}
	// TODO F-10: cek juga prefix dcs_id dari counter GetId (butuh O-3).
	return ProfileInfo{Host: host, Database: dbname}, nil
}

// TODO (O-3): nama kolom sl_dcs untuk cek duplikat (F-04, F-08).
func (m *MySQL) FindByKey(ctx context.Context, k Key) ([]string, error) {
	return nil, ErrNotImplemented
}

// TODO (O-2): 16 parameter + variabel sesi (@id,@s2,@s3,@sname,@dpp,@tax,@by,@at),
// lalu SELECT @id,@dpp,@tax,@cErr (F-11). Semua nilai lewat parameter SQL (?), tanpa string concat.
// WAJIB diuji di salinan database sebelum dipercaya.
func (m *MySQL) InsertSlDcs(ctx context.Context, r Row, createBy string) (Result, error) {
	return Result{}, ErrNotImplemented
}
