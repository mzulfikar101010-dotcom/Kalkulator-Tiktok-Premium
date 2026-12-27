//go:build windows

package main

// Program dibangun tanpa jendela (-H windowsgui). Klik dua kali exe:
//   - belum terpasang / versi lain  -> pasang ke %LOCALAPPDATA%\PaketJajanPrint, daftarkan jalan otomatis saat Windows
//                                      menyala (HKCU\...\Run), lalu jalankan di belakang
//   - versi sama sudah berjalan     -> tanya: hapus dari PC ini?
// Saat Windows menyala program dijalankan dengan "--latar": langsung bekerja di belakang tanpa pesan apa pun.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const tanpaJendela = true

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pMessageBox     = user32.NewProc("MessageBoxW")
	pRegOpenKeyEx   = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueEx  = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValue = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey    = advapi32.NewProc("RegCloseKey")
)

const judulPesan = "Paket Jajan Print"

func pesan(teks string, flag uintptr) int {
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(ptr(teks))), uintptr(unsafe.Pointer(ptr(judulPesan))), flag|0x40000) // MB_TOPMOST
	return int(r)
}

func folderData() string {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "PaketJajanPrint")
}

func exeTerpasang() string { return filepath.Join(folderData(), "PaketJajanPrint.exe") }

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func aturAutoStart(nyala bool) error {
	const HKCU, KEY_SET_VALUE = 0x80000001, 0x0002
	var h uintptr
	if r, _, _ := pRegOpenKeyEx.Call(HKCU, uintptr(unsafe.Pointer(ptr(runKey))), 0, KEY_SET_VALUE, uintptr(unsafe.Pointer(&h))); r != 0 {
		return syscall.Errno(r)
	}
	defer pRegCloseKey.Call(h)
	nama := ptr("PaketJajanPrint")
	if !nyala {
		pRegDeleteValue.Call(h, uintptr(unsafe.Pointer(nama)))
		return nil
	}
	isi, _ := syscall.UTF16FromString(`"` + exeTerpasang() + `" --latar`)
	if r, _, _ := pRegSetValueEx.Call(h, uintptr(unsafe.Pointer(nama)), 0, 1 /*REG_SZ*/, uintptr(unsafe.Pointer(&isi[0])), uintptr(len(isi)*2)); r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func salinFile(dari, ke string) error {
	in, err := os.Open(dari)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(ke)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func jalankanLatar() error {
	c := exec.Command(exeTerpasang(), "--latar")
	c.Dir = folderData()
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	return c.Start()
}

func samaPath(a, b string) bool {
	a, _ = filepath.Abs(a)
	b, _ = filepath.Abs(b)
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func persiapan(latar bool) bool {
	if latar {
		return true // dari startup Windows: langsung kerja di belakang
	}
	self, _ := os.Executable()
	vJalan, jalan := versiYangJalan()

	if jalan && vJalan == versi {
		if pesan("Paket Jajan Print sudah terpasang dan sedang berjalan di belakang (versi "+versi+").\n\n"+
			"Otomatis jalan setiap PC dinyalakan, tidak perlu dibuka lagi.\n\n"+
			"Mau MENGHAPUS program ini dari PC ini?\n(Yes = hapus, No = biarkan tetap berjalan)", 0x4|0x20) == 6 {
			hapus()
		}
		return false
	}
	if jalan {
		hentikanYangJalan() // versi lama berjalan: hentikan dulu supaya bisa diganti
	}
	if !samaPath(self, exeTerpasang()) {
		os.MkdirAll(folderData(), 0755)
		var err error
		for i := 0; i < 10; i++ {
			if err = salinFile(self, exeTerpasang()); err == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if err != nil {
			pesan("Gagal memasang program:\n"+err.Error(), 0x10)
			return false
		}
		// alamat tambahan (PaketJajanPrint.txt) ikut dipindah kalau ada
		if t := filepath.Join(filepath.Dir(self), "PaketJajanPrint.txt"); fileAda(t) {
			salinFile(t, filepath.Join(folderData(), "PaketJajanPrint.txt"))
		}
	}
	if err := aturAutoStart(true); err != nil {
		pesan("Program terpasang, tapi gagal didaftarkan agar jalan otomatis saat PC menyala:\n"+err.Error(), 0x30)
	}
	if err := jalankanLatar(); err != nil {
		pesan("Gagal menjalankan program:\n"+err.Error(), 0x10)
		return false
	}
	ok := false
	for i := 0; i < 40 && !ok; i++ {
		time.Sleep(200 * time.Millisecond)
		_, ok = versiYangJalan()
	}
	if !ok {
		pesan("Program sudah dipasang tapi belum menyala.\nCoba klik dua kali PaketJajanPrint.exe sekali lagi.", 0x30)
		return false
	}
	kata := "terpasang"
	if jalan {
		kata = "diperbarui ke versi " + versi
	}
	pesan("Paket Jajan Print sudah "+kata+" dan berjalan di belakang (tanpa jendela).\n\n"+
		"Mulai sekarang otomatis jalan setiap PC dinyalakan. Tidak perlu dibuka lagi.\n\n"+
		"Cukup buka aplikasi Paket Jajan > Print Resi > Print.\n"+
		"(Kalau Chrome minta izin akses perangkat di jaringan lokal, pilih Izinkan.)\n\n"+
		"Untuk menghapus: klik dua kali PaketJajanPrint.exe lagi.", 0x40)
	return false
}

func fileAda(p string) bool { _, err := os.Stat(p); return err == nil }

func hapus() {
	hentikanYangJalan()
	aturAutoStart(false)
	pesan("Paket Jajan Print sudah dihapus dari PC ini dan tidak jalan otomatis lagi.\n\nKalau nanti mau dipakai lagi, klik dua kali PaketJajanPrint.exe.", 0x40)
	// hapus folder program sesudah proses ini selesai (exe yang sedang dipakai tidak bisa dihapus)
	c := exec.Command("cmd", "/c", "ping 127.0.0.1 -n 3 >nul & rmdir /s /q \""+folderData()+"\"")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	c.Start()
}
