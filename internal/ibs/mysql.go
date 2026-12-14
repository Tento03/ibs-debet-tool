package ibs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"ibs-debet-tool/internal/config"

	"github.com/go-sql-driver/mysql"
)

type MySQL struct {
	db   *sql.DB
	b    config.Branch
	mu   sync.Mutex
	conn *sql.Conn
}

// Open memakai SATU koneksi per job (F-09): variabel sesi @id, @dpp, @cErr, dan GET_LOCK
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

func (m *MySQL) singleConn(ctx context.Context) (*sql.Conn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != nil {
		return m.conn, nil
	}
	c, err := m.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	m.conn = c
	return m.conn, nil
}

func (m *MySQL) Close() error {
	m.mu.Lock()
	if m.conn != nil {
		_ = m.conn.Close()
		m.conn = nil
	}
	m.mu.Unlock()
	return m.db.Close()
}

// CheckProfile membaca host, nama database, dan preview calon dcs_id dari GetId tanpa menambah counter sy_id (F-10).
func (m *MySQL) CheckProfile(ctx context.Context) (ProfileInfo, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return ProfileInfo{}, err
	}
	var host, dbname string
	if err := conn.QueryRowContext(ctx, `SELECT @@hostname, DATABASE()`).Scan(&host, &dbname); err != nil {
		return ProfileInfo{}, err
	}
	info := ProfileInfo{Host: host, Database: dbname}
	info.NextDcsID = m.previewNextDcsID(ctx, conn)
	return info, nil
}

func (m *MySQL) previewNextDcsID(ctx context.Context, conn *sql.Conn) string {
	var y1t, y1a, m1 string
	if err := conn.QueryRowContext(
		ctx,
		`SELECT DATE_FORMAT(period,'%y'), DATE_FORMAT(period,'%Y'), DATE_FORMAT(period,'%m') FROM sy_const WHERE id='WS' LIMIT 1`,
	).Scan(&y1t, &y1a, &m1); err != nil {
		return ""
	}

	var formatStr, nextNum string
	if err := conn.QueryRowContext(
		ctx,
		`SELECT format, LPAD(number+1, GREATEST(LENGTH(number+1), number_len), '0') FROM sy_id WHERE id='sl_dcs_id' LIMIT 1`,
	).Scan(&formatStr, &nextNum); err != nil {
		return ""
	}

	out := formatStr
	out = strings.ReplaceAll(out, "$N", nextNum)
	out = strings.ReplaceAll(out, "$Y1T", y1t)
	out = strings.ReplaceAll(out, "$Y1A", y1a)
	out = strings.ReplaceAll(out, "$M1", m1)

	if strings.Contains(out, "$C") || strings.Contains(out, "$I") || strings.Contains(out, "$U") {
		var corID, uniID, braID string
		err := conn.QueryRowContext(
			ctx,
			`SELECT LPAD(cor_id,2,'0'), LPAD(uni_id,2,'0'), LPAD(bra_id,2,'0') FROM sbm_sys.instance WHERE db = LEFT(DATABASE(), 3) LIMIT 1`,
		).Scan(&corID, &uniID, &braID)
		if err != nil {
			return ""
		}
		out = strings.ReplaceAll(out, "$C", corID)
		out = strings.ReplaceAll(out, "$I", uniID)
		out = strings.ReplaceAll(out, "$U", braID)
	}
	return out
}

func (m *MySQL) AcquireLock(ctx context.Context, lockName string) (func() error, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return nil, err
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, 0)`, lockName).Scan(&got); err != nil {
		return nil, fmt.Errorf("gagal GET_LOCK: %w", err)
	}
	if !got.Valid || got.Int64 != 1 {
		return nil, fmt.Errorf("kunci cabang %q sedang dipakai proses lain di MySQL", lockName)
	}
	return func() error {
		_, err := conn.ExecContext(context.Background(), `SELECT RELEASE_LOCK(?)`, lockName)
		return err
	}, nil
}

// SupplierExists memeriksa apakah sup_id terdaftar di ms_sup dengan mod_id='CS' seperti di InsertSlDcs (F-04).
func (m *MySQL) SupplierExists(ctx context.Context, supID string) (bool, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return false, err
	}
	var supName sql.NullString
	err = conn.QueryRowContext(ctx, `SELECT sup_name FROM ms_sup WHERE sup_id = ? AND mod_id = 'CS' LIMIT 1`, supID).Scan(&supName)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return supName.Valid && supName.String != "", nil
}

// FindByKey mencari nota aktif (is_cancel = 0) di sl_dcs dengan kunci duplikat F-06 (F-04, F-08).
func (m *MySQL) FindByKey(ctx context.Context, k Key) ([]string, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(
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

// InsertSlDcs memanggil prosedur InsertSlDcs pada koneksi tunggal job (F-11).
// Semua nilai dikirim lewat placeholder SQL (?), variabel sesi di-reset sebelum CALL,
// dan pesan penolakan prosedur dibaca dari @cErr (termasuk saat prosedur memicu `SELECT err`).
func (m *MySQL) InsertSlDcs(ctx context.Context, r Row, createBy string) (Result, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return Result{}, err
	}

	var subID2, subID3 sql.NullString
	if r.SubID == 7 || (r.SubID == 203 && r.SubID2 != 0) {
		subID2 = sql.NullString{String: strconv.Itoa(r.SubID2), Valid: true}
	}
	if r.SubID >= 1 && r.SubID <= 3 {
		subID3 = sql.NullString{String: strconv.Itoa(r.SubID3), Valid: true}
	}

	_, err = conn.ExecContext(
		ctx,
		`SET @id = NULL, @ref = NULL, @sup = ?, @sub = ?, @s2 = ?, @s3 = ?,
		     @cha = ?, @dt = ?, @rem = ?, @sname = NULL, @amt = ?, @ppn = ?,
		     @dpp = NULL, @tax = NULL, @by = ?, @at = NULL,
		     @cErr = NULL, @sel_id = NULL, @sel_date = NULL`,
		r.SupID,
		strconv.Itoa(r.SubID),
		subID2,
		subID3,
		r.ChaID,
		r.Tgl,
		r.Remark,
		r.Amt,
		r.PerPPN,
		createBy,
	)
	if err != nil {
		return Result{}, fmt.Errorf("gagal menyiapkan variabel sesi InsertSlDcs: %w", err)
	}

	_, callErr := conn.ExecContext(
		ctx,
		`CALL InsertSlDcs(@id, @ref, @sup, @sub, @s2, @s3, @cha, @dt, @rem, @sname, @amt, @ppn, @dpp, @tax, @by, @at)`,
	)

	var outID, outDPP, outTax, outCErr string
	scanErr := conn.QueryRowContext(
		ctx,
		`SELECT IFNULL(CAST(@id AS CHAR), ''), IFNULL(CAST(@dpp AS CHAR), ''), IFNULL(CAST(@tax AS CHAR), ''), IFNULL(CAST(@cErr AS CHAR), '')`,
	).Scan(&outID, &outDPP, &outTax, &outCErr)

	if callErr != nil {
		if scanErr == nil && outCErr != "" {
			return Result{DcsID: outID, DPP: outDPP, Tax: outTax, CErr: outCErr}, nil
		}
		var myErr *mysql.MySQLError
		if errors.As(callErr, &myErr) && myErr.Number == 1054 {
			return Result{CErr: callErr.Error()}, nil
		}
		return Result{}, callErr
	}
	if scanErr != nil {
		return Result{}, fmt.Errorf("gagal membaca output InsertSlDcs: %w", scanErr)
	}
	if outCErr != "" {
		return Result{DcsID: outID, DPP: outDPP, Tax: outTax, CErr: outCErr}, nil
	}
	if outID == "" {
		return Result{CErr: "prosedur InsertSlDcs selesai tanpa mengisi @id (cek sbm_sys.instance/sy_id)"}, nil
	}

	// Lengkapi kolom cetak & validasi sl_dcs sesuai standar data IBS (diisi nama operator, bukan SYS-CAN).
	if _, err := conn.ExecContext(
		ctx,
		`UPDATE sl_dcs
		 SET cnt_print = 1, print_use_id = ?, print_dt = NOW(), valid_use_id = ?, valid_dt = NOW()
		 WHERE dcs_id = ?`,
		createBy, createBy, outID,
	); err != nil {
		return Result{}, fmt.Errorf("nota %s terinput tetapi gagal mengisi print/validasi sl_dcs: %w", outID, err)
	}

	return Result{
		DcsID: outID,
		DPP:   outDPP,
		Tax:   outTax,
	}, nil
}

func (m *MySQL) GetSupplierBuyTotal(ctx context.Context, supID string) (float64, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return 0, err
	}
	var total float64
	err = conn.QueryRowContext(
		ctx,
		`SELECT COALESCE(amt_buy, 0) FROM ms_sup WHERE sup_id = ? AND mod_id = 'CS' LIMIT 1`,
		supID,
	).Scan(&total)
	if err != nil {
		return 0, err
	}
	return total, nil
}

func (m *MySQL) GetCarOthersTotals(ctx context.Context, chaIDs []string) (map[string]float64, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(chaIDs))
	const chunkSize = 400
	for start := 0; start < len(chaIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(chaIDs) {
			end = len(chaIDs)
		}
		chunk := chaIDs[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, c := range chunk {
			args[i] = c
		}
		rows, err := conn.QueryContext(
			ctx,
			`SELECT cha_id, COALESCE(amt_others, 0) FROM ms_sl_car WHERE cha_id IN (`+placeholders+`)`,
			args...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var cha string
			var amt float64
			if err := rows.Scan(&cha, &amt); err != nil {
				_ = rows.Close()
				return nil, err
			}
			out[strings.ToUpper(strings.TrimSpace(cha))] = amt
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func (m *MySQL) GetNotesByIDs(ctx context.Context, dcsIDs []string) (map[string]NoteRecord, error) {
	conn, err := m.singleConn(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NoteRecord, len(dcsIDs))
	const chunkSize = 400
	for start := 0; start < len(dcsIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(dcsIDs) {
			end = len(dcsIDs)
		}
		chunk := dcsIDs[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := conn.QueryContext(
			ctx,
			`SELECT dcs_id, cha_id, sup_id, COALESCE(sub_id, '0'), COALESCE(amt, 0), COALESCE(per_ppn, 0), COALESCE(is_cancel, 0) FROM sl_dcs WHERE dcs_id IN (`+placeholders+`)`,
			args...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var rec NoteRecord
			var subRaw string
			if err := rows.Scan(&rec.DcsID, &rec.ChaID, &rec.SupID, &subRaw, &rec.Amt, &rec.PerPPN, &rec.IsCancel); err != nil {
				_ = rows.Close()
				return nil, err
			}
			rec.SubID, _ = strconv.Atoi(strings.TrimSpace(subRaw))
			rec.ChaID = strings.ToUpper(strings.TrimSpace(rec.ChaID))
			rec.SupID = strings.ToUpper(strings.TrimSpace(rec.SupID))
			out[rec.DcsID] = rec
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}
