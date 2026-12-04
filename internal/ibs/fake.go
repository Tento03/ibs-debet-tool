package ibs

import (
	"context"
	"fmt"
)

// Fake: database palsu untuk uji unit runner, preview, dan rekonsiliasi.
type Fake struct {
	Notes     map[Key][]string
	Suppliers map[string]bool
	Next      int
	FailOn    map[int]string // seq -> pesan @cErr
	Profile   ProfileInfo
}

func NewFake() *Fake {
	return &Fake{
		Notes:     map[Key][]string{},
		Suppliers: map[string]bool{"INT130100044": true},
		Next:      1,
		FailOn:    map[int]string{},
	}
}

func (f *Fake) Close() error { return nil }
func (f *Fake) CheckProfile(context.Context) (ProfileInfo, error) { return f.Profile, nil }
func (f *Fake) SupplierExists(_ context.Context, supID string) (bool, error) {
	return f.Suppliers[supID], nil
}
func (f *Fake) FindByKey(_ context.Context, k Key) ([]string, error) { return f.Notes[k], nil }
func (f *Fake) InsertSlDcs(_ context.Context, r Row, _ string) (Result, error) {
	if msg, bad := f.FailOn[r.Seq]; bad {
		return Result{CErr: msg}, nil
	}
	id := fmt.Sprintf("2613%06d", f.Next)
	f.Next++
	f.Notes[r.Key()] = append(f.Notes[r.Key()], id)
	return Result{DcsID: id}, nil
}
