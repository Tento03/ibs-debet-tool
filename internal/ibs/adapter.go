// Package ibs memisahkan semua akses ke database IBS di balik satu antarmuka,
// supaya runner dan rekonsiliasi bisa diuji dengan database palsu (lihat fake.go).
package ibs

import (
	"context"
	"errors"
)

var ErrNotImplemented = errors.New("belum diimplementasikan")

// Row = format kanonik (F-02): seq,tgl,sup_id,sub_id,sub_id2,sub_id3,cha_id,amt,per_ppn,remark
type Row struct {
	Seq    int     `json:"seq"`
	Tgl    string  `json:"tgl"`
	SupID  string  `json:"sup_id"`
	SubID  int     `json:"sub_id"`
	SubID2 int     `json:"sub_id2"`
	SubID3 int     `json:"sub_id3"`
	ChaID  string  `json:"cha_id"`
	Amt    int64   `json:"amt"`
	PerPPN float64 `json:"per_ppn"`
	Remark string  `json:"remark"`
}

// Key = kunci duplikat (F-06): (cha_id, sup_id, sub_id, amt).
type Key struct {
	ChaID string `json:"cha_id"`
	SupID string `json:"sup_id"`
	SubID int    `json:"sub_id"`
	Amt   int64  `json:"amt"`
}

func (r Row) Key() Key { return Key{r.ChaID, r.SupID, r.SubID, r.Amt} }

// Result dari satu panggilan InsertSlDcs (F-11). Nilai @dpp/@tax dicatat apa adanya.
type Result struct {
	DcsID string `json:"dcs_id"`
	DPP   string `json:"dpp"`
	Tax   string `json:"tax"`
	CErr  string `json:"c_err"` // isi @cErr; kosong = diterima prosedur
}

type ProfileInfo struct {
	Host      string `json:"host"`
	Database  string `json:"database"`
	NextDcsID string `json:"next_dcs_id,omitempty"`
}

type NoteRecord struct {
	DcsID    string  `json:"dcs_id"`
	ChaID    string  `json:"cha_id"`
	SupID    string  `json:"sup_id"`
	SubID    int     `json:"sub_id"`
	Amt      float64 `json:"amt"`
	PerPPN   float64 `json:"per_ppn"`
	IsCancel int     `json:"is_cancel"`
}

type Adapter interface {
	// CheckProfile: baca-saja. Cocokkan host, nama DB, dan preview prefix dcs_id sebelum baris pertama (F-10).
	CheckProfile(ctx context.Context) (ProfileInfo, error)
	// AcquireLock: mengunci cabang di level DB (GET_LOCK) pada koneksi job (F-09).
	AcquireLock(ctx context.Context, lockName string) (func() error, error)
	// SupplierExists: baca-saja. Memeriksa apakah sup_id terdaftar di ms_sup (F-04).
	SupplierExists(ctx context.Context, supID string) (bool, error)
	// FindByKey: baca-saja. Mengembalikan dcs_id nota aktif yang kuncinya sama di sl_dcs (F-04/F-08).
	FindByKey(ctx context.Context, k Key) ([]string, error)
	// InsertSlDcs: SATU-SATUNYA jalur tulis (F-11).
	InsertSlDcs(ctx context.Context, r Row, createBy string) (Result, error)
	// GetSupplierBuyTotal: baca-saja ms_sup.amt_buy untuk rekonsiliasi (F-15).
	GetSupplierBuyTotal(ctx context.Context, supID string) (float64, error)
	// GetCarOthersTotals: baca-saja ms_sl_car.amt_others per cha_id untuk rekonsiliasi (F-15).
	GetCarOthersTotals(ctx context.Context, chaIDs []string) (map[string]float64, error)
	// GetNotesByIDs: baca-saja sl_dcs per dcs_id untuk rekonsiliasi (F-15).
	GetNotesByIDs(ctx context.Context, dcsIDs []string) (map[string]NoteRecord, error)
	Close() error
}
