package ibs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Fake: database palsu untuk uji unit runner, preview, dan rekonsiliasi.
type Fake struct {
	Notes         map[Key][]string
	NoteDetails   map[string]NoteRecord
	Suppliers     map[string]bool
	Cars          map[string]bool
	SupplierBuy   map[string]float64
	CarOthers     map[string]float64
	Next          int
	Prefix        string
	FailOn        map[int]string // seq -> pesan @cErr
	DropConnOnSeq int            // seq -> simulasi koneksi putus (F-13)
	Locked        map[string]bool
	Profile       ProfileInfo
}

func NewFake() *Fake {
	return &Fake{
		Notes:       map[Key][]string{},
		NoteDetails: map[string]NoteRecord{},
		Suppliers:   map[string]bool{"INT130100044": true},
		SupplierBuy: map[string]float64{"INT130100044": 0},
		CarOthers:   map[string]float64{},
		Next:        1,
		Prefix:      "2613",
		FailOn:      map[int]string{},
		Locked:      map[string]bool{},
		Profile:     ProfileInfo{Host: "db-copy", Database: "ibs_copy", NextDcsID: "2613000001"},
	}
}

func (f *Fake) Close() error { return nil }

func (f *Fake) CheckProfile(context.Context) (ProfileInfo, error) {
	p := f.Profile
	if p.NextDcsID == "" && f.Prefix != "" {
		p.NextDcsID = fmt.Sprintf("%s%06d", f.Prefix, f.Next)
	}
	return p, nil
}

func (f *Fake) AcquireLock(_ context.Context, lockName string) (func() error, error) {
	if f.Locked[lockName] {
		return nil, fmt.Errorf("kunci %q sedang dipakai", lockName)
	}
	f.Locked[lockName] = true
	return func() error {
		delete(f.Locked, lockName)
		return nil
	}, nil
}

func (f *Fake) SupplierExists(_ context.Context, supID string) (bool, error) {
	return f.Suppliers[supID], nil
}

func (f *Fake) FindByKey(_ context.Context, k Key) ([]string, error) {
	return f.Notes[k], nil
}

func (f *Fake) InsertSlDcs(_ context.Context, r Row, _ string) (Result, error) {
	if f.DropConnOnSeq > 0 && r.Seq == f.DropConnOnSeq {
		return Result{}, errors.New("simulasi koneksi putus")
	}
	if msg, bad := f.FailOn[r.Seq]; bad {
		return Result{CErr: msg}, nil
	}
	prefix := f.Prefix
	if prefix == "" {
		prefix = "2613"
	}
	id := fmt.Sprintf("%s%06d", prefix, f.Next)
	f.Next++

	amtF := float64(r.Amt)
	tax := math.Round(amtF - (amtF / (1.0 + r.PerPPN/100.0)))
	dpp := amtF - tax

	f.Notes[r.Key()] = append(f.Notes[r.Key()], id)
	f.NoteDetails[id] = NoteRecord{
		DcsID:  id,
		ChaID:  r.ChaID,
		SupID:  r.SupID,
		SubID:  r.SubID,
		Amt:    amtF,
		PerPPN: r.PerPPN,
	}
	f.SupplierBuy[r.SupID] += dpp
	if f.Cars != nil {
		f.Cars[strings.ToUpper(r.ChaID)] = true
	}
	f.CarOthers[strings.ToUpper(r.ChaID)] += dpp

	return Result{
		DcsID: id,
		DPP:   fmt.Sprintf("%.2f", dpp),
		Tax:   fmt.Sprintf("%.2f", tax),
	}, nil
}

func (f *Fake) GetSupplierBuyTotal(_ context.Context, supID string) (float64, error) {
	return f.SupplierBuy[supID], nil
}

func (f *Fake) GetCarOthersTotals(_ context.Context, chaIDs []string) (map[string]float64, error) {
	out := make(map[string]float64, len(chaIDs))
	for _, c := range chaIDs {
		up := strings.ToUpper(c)
		if val, ok := f.CarOthers[up]; ok {
			out[up] = val
		} else if f.Cars != nil && f.Cars[up] {
			out[up] = 0
		} else if f.Cars == nil && len(f.CarOthers) == 0 {
			// Default bila test tidak mengisi daftar Cars secara eksplisit.
			out[up] = 0
		}
	}
	return out, nil
}

func (f *Fake) GetNotesByIDs(_ context.Context, dcsIDs []string) (map[string]NoteRecord, error) {
	out := make(map[string]NoteRecord, len(dcsIDs))
	for _, id := range dcsIDs {
		if rec, ok := f.NoteDetails[id]; ok {
			out[id] = rec
		}
	}
	return out, nil
}
