// Paket Jajan Print — program kecil untuk Windows yang menjadi jembatan antara aplikasi Paket Jajan (di Chrome)
// dan printer. Aplikasi web tidak boleh langsung menyuruh printer, jadi halaman Print mengirim gambar tiap halaman
// ke program ini (http://127.0.0.1:17777), lalu program ini yang mengirim ke printer.
//
// Dua cara kirim:
//   - "driver": lewat driver Windows (semua printer: thermal, inkjet, laser). Ukuran kertas bisa diatur dari aplikasi.
//   - "tspl"  : perintah TSPL langsung (printer label thermal seperti Xprinter XP-420B). Paling presisi dan cepat.
//
// Setiap halaman dikirim sebagai satu pekerjaan (job) di antrean Windows, dan antrean dijaga pendek (default 2).
// Tombol Cancel di aplikasi menghentikan pengiriman dan MENGHAPUS job yang masih di antrean Windows, jadi saat printer
// dinyalakan lagi tidak langsung mencetak sisa halaman.
package main

import (
	"bufio"
	"bytes"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/png"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	versi = "1.1"
	port  = 17777
)

// ---------- pengaturan cetak (dikirim dari aplikasi) ----------

type Settings struct {
	WidthMM        float64 `json:"lebar"`     // lebar kertas / label (mm)
	HeightMM       float64 `json:"tinggi"`    // tinggi kertas / label (mm)
	GapMM          float64 `json:"gap"`       // jarak antar label (TSPL), 0 = kertas sambung
	DPI            int     `json:"dpi"`       // resolusi printer (203 / 300)
	Density        int     `json:"kepekatan"` // TSPL 0-15
	Speed          int     `json:"kecepatan"` // TSPL 1-6
	Direction      int     `json:"arah"`      // TSPL 0/1
	Invert         bool    `json:"balik"`     // TSPL: balik hitam-putih (kalau hasilnya negatif)
	Threshold      int     `json:"ambang"`    // batas hitam (0-255), default 160
	UseDriverPaper bool    `json:"kertasDriver"`
	Copies         int     `json:"salinan"`
	MaxQueue       int     `json:"antrean"` // job maksimal di antrean Windows sekaligus
}

func (s *Settings) rapikan() {
	if s.DPI <= 0 {
		s.DPI = 203
	}
	if s.WidthMM <= 0 {
		s.WidthMM = 100
	}
	if s.HeightMM <= 0 {
		s.HeightMM = 150
	}
	if s.Threshold <= 0 || s.Threshold > 255 {
		s.Threshold = 160
	}
	if s.Copies <= 0 {
		s.Copies = 1
	}
	if s.Copies > 20 {
		s.Copies = 20
	}
	if s.MaxQueue <= 0 {
		s.MaxQueue = 2
	}
	if s.MaxQueue > 10 {
		s.MaxQueue = 10
	}
	if s.Density < 0 || s.Density > 15 {
		s.Density = 8
	}
	if s.Speed <= 0 || s.Speed > 12 {
		s.Speed = 4
	}
}

// ---------- antarmuka ke Windows (lihat backend_windows.go; backend_fake.go untuk uji di luar Windows) ----------

type PrinterInfo struct {
	Name    string `json:"nama"`
	Default bool   `json:"default"`
	Status  uint32 `json:"status"`
	Teks    string `json:"statusTeks"`
	Jobs    uint32 `json:"jobs"`
	Port    string `json:"port"`
	Driver  string `json:"driver"`
}

type JobInfo struct {
	ID       uint32 `json:"id"`
	Document string `json:"dokumen"`
	Status   uint32 `json:"status"`
	Teks     string `json:"statusTeks"`
	User     string `json:"user"`
}

type Backend interface {
	Printers() ([]PrinterInfo, error)
	PrintRaw(printer, doc string, data []byte) (uint32, error)
	PrintImage(printer, doc string, img *image.Gray, s Settings) (uint32, error)
	Jobs(printer string) ([]JobInfo, error)
	DeleteJob(printer string, id uint32) error
}

var be Backend = newBackend()

func statusPrinterTeks(st uint32) string {
	var t []string
	add := func(bit uint32, s string) {
		if st&bit != 0 {
			t = append(t, s)
		}
	}
	add(0x1, "dijeda")
	add(0x2, "error")
	add(0x8, "kertas macet")
	add(0x10, "kertas habis")
	add(0x40, "masalah kertas")
	add(0x80, "offline")
	add(0x400, "sedang mencetak")
	add(0x100000, "perlu dicek")
	add(0x400000, "pintu terbuka")
	add(0x1000, "tidak tersedia")
	if len(t) == 0 {
		return "siap"
	}
	return strings.Join(t, ", ")
}

func statusJobTeks(st uint32) string {
	var t []string
	add := func(bit uint32, s string) {
		if st&bit != 0 {
			t = append(t, s)
		}
	}
	add(0x1, "dijeda")
	add(0x2, "error")
	add(0x4, "menghapus")
	add(0x8, "spooling")
	add(0x10, "mencetak")
	add(0x20, "printer offline")
	add(0x40, "kertas habis")
	add(0x80, "tercetak")
	add(0x100, "terhapus")
	add(0x200, "terblokir")
	add(0x400, "perlu dicek")
	if len(t) == 0 {
		return "antre"
	}
	return strings.Join(t, ", ")
}

// ---------- gambar -> hitam putih / TSPL ----------

func keAbu(src image.Image) *image.Gray {
	if g, ok := src.(*image.Gray); ok {
		return g
	}
	b := src.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	// latar putih untuk PNG transparan
	draw.Draw(g, g.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(g, g.Bounds(), src, b.Min, draw.Over)
	return g
}

// hitamPutih: setiap titik jadi hitam (0) atau putih (255) sesuai ambang, supaya thermal tidak abu-abu/bertitik
func hitamPutih(g *image.Gray, ambang int) {
	for i, v := range g.Pix {
		if int(v) < ambang {
			g.Pix[i] = 0
		} else {
			g.Pix[i] = 255
		}
	}
}

// buatTSPL menyusun perintah TSPL: ukuran label, jarak, kepekatan, kecepatan, lalu gambar (BITMAP) dan PRINT.
// Di TSPL, bit 0 = titik hitam, bit 1 = putih.
func buatTSPL(g *image.Gray, s Settings) []byte {
	w, h := g.Bounds().Dx(), g.Bounds().Dy()
	wb := (w + 7) / 8
	var b bytes.Buffer
	f := func(format string, a ...interface{}) { fmt.Fprintf(&b, format+"\r\n", a...) }
	f("SIZE %s mm,%s mm", angka(s.WidthMM), angka(s.HeightMM))
	if s.GapMM > 0 {
		f("GAP %s mm,0 mm", angka(s.GapMM))
	} else {
		f("GAP 0,0")
	}
	f("DIRECTION %d,0", s.Direction)
	f("REFERENCE 0,0")
	f("DENSITY %d", s.Density)
	f("SPEED %d", s.Speed)
	f("CLS")
	fmt.Fprintf(&b, "BITMAP 0,0,%d,%d,0,", wb, h)
	row := make([]byte, wb)
	for y := 0; y < h; y++ {
		for i := range row {
			row[i] = 0xFF
		}
		off := y * g.Stride
		for x := 0; x < w; x++ {
			hitam := g.Pix[off+x] < 128
			if s.Invert {
				hitam = !hitam
			}
			if hitam {
				row[x>>3] &^= 0x80 >> uint(x&7)
			}
		}
		b.Write(row)
	}
	b.WriteString("\r\n")
	f("PRINT 1,%d", s.Copies)
	return b.Bytes()
}

func angka(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// ---------- pekerjaan cetak ----------

type Halaman struct {
	Index  int    `json:"i"`
	Label  string `json:"label"`
	Status string `json:"status"` // diterima, antre, terkirim, batal, gagal
	Job    uint32 `json:"job"`
	Pesan  string `json:"pesan,omitempty"`
	png    []byte
}

type Job struct {
	ID       string   `json:"id"`
	Printer  string   `json:"printer"`
	Mode     string   `json:"mode"`
	Nama     string   `json:"nama"`
	Total    int      `json:"total"`
	Set      Settings `json:"set"`
	State    string   `json:"state"` // jalan, selesai, batal, gagal
	Err      string   `json:"error,omitempty"`
	Dibuat   int64    `json:"dibuat"`
	Selesai  int64    `json:"selesaiPada,omitempty"`
	Lengkap  bool     `json:"lengkap"` // semua halaman sudah diterima dari aplikasi
	Halaman  []*Halaman `json:"halaman"`
	Printer2 string   `json:"printerStatus"`
	JobErr   string   `json:"jobStatus"`

	mu     sync.Mutex
	masuk  chan *Halaman
	batal  chan struct{}
	sekali sync.Once
}

var (
	jobsMu sync.Mutex
	jobs   = map[string]*Job{}
)

func (j *Job) salin() map[string]interface{} {
	j.mu.Lock()
	defer j.mu.Unlock()
	hs := make([]Halaman, len(j.Halaman))
	terkirim, antre, diterima := 0, 0, 0
	for i, h := range j.Halaman {
		hs[i] = *h
		hs[i].png = nil
		switch h.Status {
		case "terkirim":
			terkirim++
		case "antre":
			antre++
		}
		diterima++
	}
	return map[string]interface{}{"ok": true, "id": j.ID, "printer": j.Printer, "mode": j.Mode, "nama": j.Nama, "total": j.Total,
		"state": j.State, "error": j.Err, "lengkap": j.Lengkap, "diterima": diterima, "terkirim": terkirim, "antre": antre,
		"halaman": hs, "printerStatus": j.Printer2, "jobStatus": j.JobErr, "dibuat": j.Dibuat, "selesaiPada": j.Selesai}
}

func (j *Job) setState(s, e string) {
	j.mu.Lock()
	if j.State == "jalan" {
		j.State, j.Err, j.Selesai = s, e, time.Now().UnixMilli()
	}
	j.mu.Unlock()
}

// jalankan: mengirim halaman satu per satu. Sebelum mengirim, tunggu sampai job kita di antrean Windows kurang dari batas.
func (j *Job) jalankan() {
	defer func() {
		if r := recover(); r != nil {
			j.setState("gagal", fmt.Sprint(r))
			log.Printf("[%s] error: %v", j.ID, r)
		}
	}()
	aktif := map[uint32]*Halaman{} // job Windows yang belum keluar dari antrean
	cek := func() {
		if len(aktif) == 0 {
			return
		}
		list, err := be.Jobs(j.Printer)
		if err != nil {
			return
		}
		ada := map[uint32]JobInfo{}
		for _, x := range list {
			ada[x.ID] = x
		}
		errTeks := ""
		j.mu.Lock()
		for id, h := range aktif {
			if x, ok := ada[id]; ok {
				if x.Status&(0x2|0x20|0x40|0x200|0x400|0x1) != 0 {
					errTeks = statusJobTeks(x.Status)
				}
				continue
			}
			if h.Status == "antre" {
				h.Status = "terkirim"
			}
			delete(aktif, id)
		}
		j.JobErr = errTeks
		j.mu.Unlock()
		if ps, err := be.Printers(); err == nil {
			for _, p := range ps {
				if p.Name == j.Printer {
					j.mu.Lock()
					j.Printer2 = p.Teks
					j.mu.Unlock()
				}
			}
		}
	}
	tunggu := func(sampai func() bool) bool { // false kalau dibatalkan
		for {
			select {
			case <-j.batal:
				return false
			default:
			}
			cek()
			if sampai() {
				return true
			}
			select {
			case <-j.batal:
				return false
			case <-time.After(350 * time.Millisecond):
			}
		}
	}
	for {
		var h *Halaman
		select {
		case <-j.batal:
			return
		case h = <-j.masuk:
		case <-time.After(2 * time.Minute):
			// aplikasi berhenti mengirim (tab ditutup / internet putus): cetak yang sudah diterima saja lalu selesai
			log.Printf("[%s] 2 menit tidak ada halaman baru, pekerjaan diselesaikan dengan halaman yang sudah diterima", j.ID)
			j.mu.Lock()
			j.Lengkap = true
			j.mu.Unlock()
		}
		if h == nil && !j.Lengkap {
			continue
		}
		if h == nil { // semua halaman sudah dikirim aplikasi
			break
		}
		if !tunggu(func() bool { return len(aktif) < j.Set.MaxQueue }) {
			return
		}
		doc := fmt.Sprintf("PaketJajan %s hal %d", j.Nama, h.Index+1)
		if h.Label != "" {
			doc += " " + h.Label
		}
		var id uint32
		img, _, err := image.Decode(bytes.NewReader(h.png))
		if err == nil {
			g := keAbu(img)
			hitamPutih(g, j.Set.Threshold)
			if j.Mode == "tspl" {
				id, err = be.PrintRaw(j.Printer, doc, buatTSPL(g, j.Set))
			} else {
				for c := 0; c < j.Set.Copies && err == nil; c++ {
					id, err = be.PrintImage(j.Printer, doc, g, j.Set)
				}
			}
		}
		j.mu.Lock()
		h.png = nil
		if err != nil {
			h.Status, h.Pesan = "gagal", err.Error()
			j.mu.Unlock()
			log.Printf("[%s] halaman %d gagal: %v", j.ID, h.Index+1, err)
			j.setState("gagal", fmt.Sprintf("Halaman %d gagal dikirim ke printer: %v", h.Index+1, err))
			j.tandaiSisa("batal")
			return
		}
		h.Status, h.Job = "antre", id
		aktif[id] = h
		j.mu.Unlock()
	}
	// tunggu antrean habis
	if !tunggu(func() bool { return len(aktif) == 0 }) {
		return
	}
	j.setState("selesai", "")
	log.Printf("[%s] selesai: %d halaman ke %s", j.ID, len(j.Halaman), j.Printer)
}

func (j *Job) tandaiSisa(st string) {
	j.mu.Lock()
	for _, h := range j.Halaman {
		if h.Status == "diterima" {
			h.Status = st
		}
	}
	j.mu.Unlock()
}

// batalkan: hentikan pengiriman dan hapus semua job kita yang masih di antrean Windows.
// semua=true: hapus juga job lain di printer itu (misalnya sisa print dari Chrome).
func (j *Job) batalkan(semua bool) (int, error) {
	j.sekali.Do(func() { close(j.batal) })
	j.setState("batal", "")
	time.Sleep(150 * time.Millisecond)
	hapus := 0
	var lastErr error
	list, err := be.Jobs(j.Printer)
	if err != nil {
		lastErr = err
	}
	j.mu.Lock()
	milik := map[uint32]*Halaman{}
	for _, h := range j.Halaman {
		if h.Job != 0 && h.Status == "antre" {
			milik[h.Job] = h
		}
		if h.Status == "diterima" {
			h.Status = "batal"
		}
	}
	j.mu.Unlock()
	for _, x := range list {
		h, punya := milik[x.ID]
		if !punya && !semua {
			continue
		}
		if e := be.DeleteJob(j.Printer, x.ID); e != nil {
			lastErr = e
			continue
		}
		hapus++
		if punya {
			j.mu.Lock()
			h.Status = "batal"
			j.mu.Unlock()
		}
	}
	// job kita yang sudah tidak ada di antrean = sudah sampai ke printer
	j.mu.Lock()
	for _, h := range milik {
		if h.Status == "antre" {
			h.Status = "terkirim"
		}
	}
	j.mu.Unlock()
	log.Printf("[%s] DIBATALKAN, %d job dihapus dari antrean %s", j.ID, hapus, j.Printer)
	return hapus, lastErr
}

// ---------- HTTP ----------

var izinTambahan []string

func bacaIzin() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	f, err := os.Open(filepath.Join(filepath.Dir(exe), "PaketJajanPrint.txt"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		t := strings.TrimRight(strings.TrimSpace(sc.Text()), "/")
		if t != "" && !strings.HasPrefix(t, "#") {
			izinTambahan = append(izinTambahan, strings.ToLower(t))
		}
	}
}

var ditolak = map[string]bool{}

// asalBoleh: hanya aplikasi Paket Jajan (GitHub Pages, file lokal, localhost, atau alamat di PaketJajanPrint.txt)
func asalBoleh(o string) bool {
	o = strings.ToLower(strings.TrimRight(o, "/"))
	if o == "" || o == "null" || strings.HasSuffix(o, ".github.io") ||
		strings.HasPrefix(o, "http://localhost") || strings.HasPrefix(o, "http://127.0.0.1") || strings.HasPrefix(o, "https://localhost") {
		return true
	}
	for _, x := range izinTambahan {
		if o == x {
			return true
		}
	}
	return false
}

func tulisJSON(w http.ResponseWriter, kode int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(kode)
	json.NewEncoder(w).Encode(v)
}

func gagal(w http.ResponseWriter, kode int, pesan string) {
	tulisJSON(w, kode, map[string]interface{}{"ok": false, "error": pesan})
}

func cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if !asalBoleh(o) {
			if !ditolak[o] {
				ditolak[o] = true
				log.Printf("AKSES DITOLAK dari %s. Kalau ini alamat aplikasimu, tulis alamat itu di file PaketJajanPrint.txt (di folder yang sama dengan program ini), lalu buka ulang program.", o)
			}
			gagal(w, 403, "Alamat ini tidak diizinkan memakai printer.")
			return
		}
		if o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Private-Network", "true") // Chrome: halaman https boleh memanggil 127.0.0.1
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		h(w, r)
	}
}

func ambilJob(id string) *Job {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	return jobs[id]
}

func handleStatus(w http.ResponseWriter, r *http.Request) {
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "app": "Paket Jajan Print", "versi": versi, "port": port})
}

func handlePrinters(w http.ResponseWriter, r *http.Request) {
	ps, err := be.Printers()
	if err != nil {
		gagal(w, 500, "Tidak bisa membaca daftar printer: "+err.Error())
		return
	}
	sort.Slice(ps, func(a, b int) bool { return strings.ToLower(ps[a].Name) < strings.ToLower(ps[b].Name) })
	if ps == nil {
		ps = []PrinterInfo{}
	}
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "printers": ps})
}

func handleAntrean(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("printer")
	list, err := be.Jobs(p)
	if err != nil {
		gagal(w, 500, err.Error())
		return
	}
	if list == nil {
		list = []JobInfo{}
	}
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "jobs": list})
}

func handleKosongkan(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Printer string `json:"printer"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&d)
	// hentikan juga pekerjaan kita yang masih berjalan di printer ini
	jobsMu.Lock()
	var jalan []*Job
	for _, j := range jobs {
		if j.Printer == d.Printer && j.State == "jalan" {
			jalan = append(jalan, j)
		}
	}
	jobsMu.Unlock()
	for _, j := range jalan {
		j.batalkan(false)
	}
	list, err := be.Jobs(d.Printer)
	if err != nil {
		gagal(w, 500, err.Error())
		return
	}
	n, gagalN := 0, 0
	for _, x := range list {
		if be.DeleteJob(d.Printer, x.ID) == nil {
			n++
		} else {
			gagalN++
		}
	}
	log.Printf("Antrean %s dikosongkan: %d job dihapus", d.Printer, n)
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "dihapus": n, "gagal": gagalN})
}

// daftar pekerjaan yang masih berjalan (supaya halaman Print yang dibuka ulang tetap bisa menekan Cancel)
func handleJobs(w http.ResponseWriter, r *http.Request) {
	jobsMu.Lock()
	var out []map[string]interface{}
	for _, j := range jobs {
		j.mu.Lock()
		jalan := j.State == "jalan"
		j.mu.Unlock()
		if jalan {
			out = append(out, j.salin())
		}
	}
	jobsMu.Unlock()
	if out == nil {
		out = []map[string]interface{}{}
	}
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "jobs": out})
}

func handleJobBaru(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Printer string   `json:"printer"`
		Mode    string   `json:"mode"`
		Nama    string   `json:"nama"`
		Total   int      `json:"total"`
		Set     Settings `json:"set"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&d); err != nil {
		gagal(w, 400, "Data tidak valid.")
		return
	}
	if d.Printer == "" {
		gagal(w, 400, "Printer belum dipilih.")
		return
	}
	if d.Total <= 0 || d.Total > 5000 {
		gagal(w, 400, "Jumlah halaman tidak valid.")
		return
	}
	if d.Mode != "tspl" {
		d.Mode = "driver"
	}
	d.Set.rapikan()
	j := &Job{ID: strconv.FormatInt(time.Now().UnixNano(), 36), Printer: d.Printer, Mode: d.Mode, Nama: d.Nama, Total: d.Total, Set: d.Set,
		State: "jalan", Dibuat: time.Now().UnixMilli(), masuk: make(chan *Halaman, d.Total+1), batal: make(chan struct{})}
	jobsMu.Lock()
	// buang catatan lama
	for id, x := range jobs {
		if x.State != "jalan" && time.Since(time.UnixMilli(x.Dibuat)) > 6*time.Hour {
			delete(jobs, id)
		}
	}
	jobs[j.ID] = j
	jobsMu.Unlock()
	go j.jalankan()
	log.Printf("[%s] mulai: %d halaman ke %s (%s, %gx%g mm)", j.ID, j.Total, j.Printer, j.Mode, d.Set.WidthMM, d.Set.HeightMM)
	tulisJSON(w, 200, map[string]interface{}{"ok": true, "id": j.ID})
}

func handleJob(w http.ResponseWriter, r *http.Request) {
	// /job/{id}, /job/{id}/halaman, /job/{id}/lengkap, /job/{id}/batal
	bag := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/job/"), "/"), "/")
	j := ambilJob(bag[0])
	if j == nil {
		gagal(w, 404, "Pekerjaan print tidak ditemukan (program mungkin sudah dibuka ulang).")
		return
	}
	aksi := ""
	if len(bag) > 1 {
		aksi = bag[1]
	}
	switch aksi {
	case "":
		tulisJSON(w, 200, j.salin())
	case "halaman":
		if r.Method != http.MethodPost {
			gagal(w, 405, "POST")
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 40<<20))
		if err != nil || len(data) == 0 {
			gagal(w, 400, "Gambar halaman kosong.")
			return
		}
		i, _ := strconv.Atoi(r.URL.Query().Get("i"))
		h := &Halaman{Index: i, Label: r.URL.Query().Get("label"), Status: "diterima", png: data}
		j.mu.Lock()
		if j.State != "jalan" || j.Lengkap || len(j.Halaman) >= j.Total {
			st := j.State
			j.mu.Unlock()
			tulisJSON(w, 200, map[string]interface{}{"ok": false, "state": st, "error": "Pekerjaan sudah " + st + "."})
			return
		}
		j.Halaman = append(j.Halaman, h)
		j.mu.Unlock()
		j.masuk <- h
		tulisJSON(w, 200, map[string]interface{}{"ok": true})
	case "lengkap":
		j.mu.Lock()
		if !j.Lengkap {
			j.Lengkap = true
			j.mu.Unlock()
			j.masuk <- nil
		} else {
			j.mu.Unlock()
		}
		tulisJSON(w, 200, map[string]interface{}{"ok": true})
	case "batal":
		var d struct {
			Semua bool `json:"semua"`
		}
		json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&d)
		n, err := j.batalkan(d.Semua)
		out := j.salin()
		out["dihapus"] = n
		if err != nil {
			out["peringatan"] = "Sebagian job tidak bisa dihapus: " + err.Error()
		}
		tulisJSON(w, 200, out)
	default:
		gagal(w, 404, "?")
	}
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	latar := len(os.Args) > 1 && os.Args[1] == "--latar"
	// Windows: klik dua kali = pasang / perbarui / hapus, lalu program jalan di belakang tanpa jendela (platform_windows.go)
	if !persiapan(latar) {
		return
	}
	siapkanLog()
	judul()
	bacaIzin()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		log.Printf("Port %d sudah dipakai: program sudah berjalan.", port)
		return
	}
	tulisKunciStop()
	mux := http.NewServeMux()
	mux.HandleFunc("/berhenti", handleBerhenti)
	mux.HandleFunc("/status", cors(handleStatus))
	mux.HandleFunc("/printers", cors(handlePrinters))
	mux.HandleFunc("/antrean", cors(handleAntrean))
	mux.HandleFunc("/kosongkan", cors(handleKosongkan))
	mux.HandleFunc("/jobs", cors(handleJobs))
	mux.HandleFunc("/job", cors(handleJobBaru))
	mux.HandleFunc("/job/", cors(handleJob))
	log.Printf("Paket Jajan Print %s siap di port %d", versi, port)
	if ps, err := be.Printers(); err == nil {
		for _, p := range ps {
			log.Printf("  printer: %s (default=%v)", p.Name, p.Default)
		}
	}
	log.Fatal(http.Serve(ln, mux))
}

// ---------- berhenti (dipakai saat memperbarui / menghapus program) ----------
// Butuh kunci acak yang hanya ada di file di PC ini, jadi website tidak bisa mematikan program.

var kunciStop string

func tulisKunciStop() {
	b := make([]byte, 16)
	crand.Read(b)
	kunciStop = hex.EncodeToString(b)
	os.MkdirAll(folderData(), 0755)
	os.WriteFile(filepath.Join(folderData(), "kunci.txt"), []byte(kunciStop), 0600)
}

func handleBerhenti(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || kunciStop == "" || r.Header.Get("X-PJP-Stop") != kunciStop {
		gagal(w, 403, "tidak boleh")
		return
	}
	tulisJSON(w, 200, map[string]interface{}{"ok": true})
	log.Printf("Program dihentikan (memperbarui / menghapus).")
	go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
}

// minta program yang sedang berjalan untuk berhenti
func hentikanYangJalan() bool {
	k, err := os.ReadFile(filepath.Join(folderData(), "kunci.txt"))
	if err != nil {
		return false
	}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/berhenti", port), nil)
	req.Header.Set("X-PJP-Stop", strings.TrimSpace(string(k)))
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	for i := 0; i < 30; i++ { // tunggu port bebas
		time.Sleep(200 * time.Millisecond)
		if _, ok := versiYangJalan(); !ok {
			return true
		}
	}
	return false
}

// versi program yang sedang berjalan di PC ini (kalau ada)
func versiYangJalan() (string, bool) {
	c := &http.Client{Timeout: 1500 * time.Millisecond}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/status", port))
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	var d struct {
		Versi string `json:"versi"`
	}
	json.NewDecoder(res.Body).Decode(&d)
	return d.Versi, true
}

// catatan kerja disimpan di file (program tanpa jendela), maksimal sekitar 1 MB
func siapkanLog() {
	if !tanpaJendela {
		return
	}
	os.MkdirAll(folderData(), 0755)
	p := filepath.Join(folderData(), "log.txt")
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		os.Rename(p, p+".lama")
	}
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		log.SetOutput(f)
	}
}

func judul() {
	if tanpaJendela {
		return
	}
	setJudulJendela("Paket Jajan Print " + versi)
	fmt.Println()
	fmt.Println("  ==============================================")
	fmt.Println("   PAKET JAJAN PRINT  v" + versi)
	fmt.Println("   Jembatan aplikasi Paket Jajan ke printer")
	fmt.Println("  ==============================================")
	fmt.Println()
}

func tungguEnter() {
	fmt.Print("  Tekan Enter untuk menutup...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
