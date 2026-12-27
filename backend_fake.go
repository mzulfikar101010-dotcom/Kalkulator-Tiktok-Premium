//go:build !windows

package main

// Printer tiruan untuk uji di luar Windows: setiap job "tercetak" setelah FAKE_MS milidetik (default 700).
// Hasil cetak disimpan ke folder FAKE_OUT (kalau diisi) supaya bisa dilihat.

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type fakeJob struct {
	id   uint32
	doc  string
	t    time.Time
	data int
}

type fakeBackend struct {
	mu   sync.Mutex
	next uint32
	q    map[string][]*fakeJob
	ms   int
	out  string
	mati map[string]bool
}

func newBackend() Backend {
	ms, _ := strconv.Atoi(os.Getenv("FAKE_MS"))
	if ms <= 0 {
		ms = 700
	}
	return &fakeBackend{next: 100, q: map[string][]*fakeJob{}, ms: ms, out: os.Getenv("FAKE_OUT"), mati: map[string]bool{}}
}

func setJudulJendela(string) {}

// printer "Thermal Mati" tidak pernah mencetak (seolah macet) supaya pembatalan bisa diuji
func (f *fakeBackend) jalan(p string) {
	if p == "Thermal Mati" {
		return
	}
	now := time.Now()
	q := f.q[p]
	for len(q) > 0 && now.Sub(q[0].t) > time.Duration(f.ms)*time.Millisecond {
		q = q[1:]
		if len(q) > 0 {
			q[0].t = now
		}
	}
	f.q[p] = q
}

func (f *fakeBackend) Printers() ([]PrinterInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := []string{"Xprinter XP-420B", "Thermal Mati", "EPSON L3210 Series"}
	out := []PrinterInfo{}
	for i, n := range names {
		f.jalan(n)
		st := uint32(0)
		if n == "Thermal Mati" {
			st = 0x80
		}
		out = append(out, PrinterInfo{Name: n, Default: i == 0, Status: st, Teks: statusPrinterTeks(st), Jobs: uint32(len(f.q[n])), Port: "USB001", Driver: "fake"})
	}
	return out, nil
}

func (f *fakeBackend) add(p, doc string, n int) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	j := &fakeJob{id: f.next, doc: doc, t: time.Now(), data: n}
	if len(f.q[p]) > 0 {
		j.t = time.Now().Add(time.Hour) // menunggu giliran
	}
	f.q[p] = append(f.q[p], j)
	return j.id
}

func (f *fakeBackend) PrintRaw(p, doc string, data []byte) (uint32, error) {
	if f.out != "" {
		os.WriteFile(filepath.Join(f.out, fmt.Sprintf("%d.tspl", f.next+1)), data, 0644)
	}
	return f.add(p, doc, len(data)), nil
}

func (f *fakeBackend) PrintImage(p, doc string, g *image.Gray, s Settings) (uint32, error) {
	if f.out != "" {
		fh, _ := os.Create(filepath.Join(f.out, fmt.Sprintf("%d.png", f.next+1)))
		png.Encode(fh, g)
		fh.Close()
	}
	return f.add(p, doc, len(g.Pix)), nil
}

func (f *fakeBackend) Jobs(p string) ([]JobInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jalan(p)
	out := []JobInfo{}
	for i, j := range f.q[p] {
		st := uint32(0)
		if i == 0 {
			st = 0x10
		}
		if p == "Thermal Mati" {
			st = 0x20
		}
		out = append(out, JobInfo{ID: j.id, Document: j.doc, Status: st, Teks: statusJobTeks(st), User: "kasir"})
	}
	return out, nil
}

func (f *fakeBackend) DeleteJob(p string, id uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := f.q[p]
	for i, j := range q {
		if j.id == id {
			f.q[p] = append(q[:i:i], q[i+1:]...)
			if i == 0 && len(f.q[p]) > 0 {
				f.q[p][0].t = time.Now()
			}
			return nil
		}
	}
	return fmt.Errorf("job %d tidak ada", id)
}
