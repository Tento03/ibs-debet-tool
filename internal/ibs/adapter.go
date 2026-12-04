// Package ibs memisahkan semua akses ke database IBS di balik satu antarmuka,
// supaya runner dan rekonsiliasi bisa diuji dengan database palsu (lihat fake.go).
package ibs

import (
	"context"
	"errors"
)

var ErrNotImplemented = errors.New("belum diimplementasikan: tunggu hasil SHOW CREATE PROCEDURE InsertSlDcs dan struktur sl_dcs")

// Row = format kanonik (F-02): seq,tgl,sup_id,sub_id,sub_id2,sub_id3,cha_id,amt,per_ppn,remark
type Row struct {
	Seq    int
	Tgl    string
	SupID  string
	SubID  int
	SubID2 int
	SubID3 int
	ChaID  string
	Amt    int64
	PerPPN float64
	Remark string
}

// Key = kunci duplikat (F-06): (cha_id, sup_id, sub_id, amt).
type Key struct {
	ChaID string
	SupID string
	SubID int
	Amt   int64
}

func (r Row) Key() Key { return Key{r.ChaID, r.SupID, r.SubID, r.Amt} }

// Result dari satu panggilan InsertSlDcs (F-11). Nilai @dpp/@tax dicatat apa adanya.
type Result struct {
	DcsID string
	DPP   string
	Tax   string
	CErr  string // isi @cErr; kosong = diterima prosedur
}

type ProfileInfo struct {
	Host     string
	Database string
}

type Adapter interface {
	// CheckProfile: baca-saja. Dipakai untuk cocokkan profil cabang sebelum baris pertama (F-10).
	CheckProfile(ctx context.Context) (ProfileInfo, error)
	// FindByKey: baca-saja. Mengembalikan dcs_id nota yang kuncinya sama di sl_dcs (F-04/F-08).
	FindByKey(ctx context.Context, k Key) ([]string, error)
	// InsertSlDcs: SATU-SATUNYA jalur tulis (F-11).
	InsertSlDcs(ctx context.Context, r Row, createBy string) (Result, error)
	Close() error
}
