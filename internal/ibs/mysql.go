package ibs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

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
	// TODO F-10: cek juga prefix dcs_id dari counter GetId (O-3).
	return ProfileInfo{Host: host, Database: dbname}, nil
}

// SupplierExists memeriksa apakah sup_id terdaftar di ms_sup dengan mod_id='CS' seperti di InsertSlDcs (F-04).
func (m *MySQL) SupplierExists(ctx context.Context, supID string) (bool, error) {
	var supName string
	err := m.db.QueryRowContext(ctx, `SELECT sup_name FROM ms_sup WHERE sup_id = ? AND mod_id = 'CS' LIMIT 1`, supID).Scan(&supName)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return supName != "", nil
}

// FindByKey mencari nota aktif (is_cancel = 0) di sl_dcs dengan kunci duplikat F-06 (F-04, F-08).
func (m *MySQL) FindByKey(ctx context.Context, k Key) ([]string, error) {
	rows, err := m.db.QueryContext(
		ctx,
		`SELECT dcs_id FROM sl_dcs WHERE cha_id = ? AND sup_id = ? AND sub_id = ? AND amt = ? AND is_cancel = 0`,
		k.ChaID, k.SupID, strconv.Itoa(k.SubID), k.Amt,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// TODO (R2 / butuh uji di salinan DB): 16 parameter + variabel sesi (@id,@s2,@s3,@sname,@dpp,@tax,@by,@at),
// reset @cErr/@sel_id/@sel_date sebelum CALL, dan baca IFNULL(@cErr,'') saat SELECT err terjadi (F-11).
func (m *MySQL) InsertSlDcs(ctx context.Context, r Row, createBy string) (Result, error) {
	return Result{}, ErrNotImplemented
}
