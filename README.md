# Paket Jajan Print (PaketJajanPrint.exe)

Program kecil untuk Windows yang menghubungkan menu **Print Resi > Print** dengan printer.
Browser tidak boleh langsung menyuruh printer, jadi halaman Print mengirim gambar tiap halaman ke program ini
(`http://127.0.0.1:17777`), lalu program ini yang mengirim ke printer lewat antrean Windows.

- **Thermal label langsung (TSPL)**: untuk printer label seperti Xprinter XP-420B. Ukuran label, jarak, kepekatan, dan kecepatan diatur dari aplikasi.
- **Lewat driver Windows**: untuk semua printer (inkjet, laser, thermal lain).
- Setiap halaman jadi satu job, dan antrean Windows dijaga pendek (default 2 halaman).
- **Cancel print** menghentikan pengiriman dan menghapus job yang masih di antrean Windows.

## Cara kerja di Windows

Klik dua kali sekali: program memasang dirinya ke `%LOCALAPPDATA%\PaketJajanPrint`, didaftarkan jalan otomatis saat Windows menyala
(HKCU\...\Run, terlihat di Settings > Apps > Startup), lalu berjalan di belakang tanpa jendela. Catatan kerja ada di `log.txt` di folder itu.
Klik dua kali exe versi baru = memperbarui. Klik dua kali saat sudah berjalan = pilihan untuk menghapus.

## Build

```
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o PaketJajanPrint.exe .
```

Di luar Windows, `go build` memakai printer tiruan (backend_fake.go) untuk uji.

## Alamat yang diizinkan

Yang diizinkan: `*.github.io`, file lokal, dan localhost. Kalau aplikasi dibuka dari alamat lain, tulis alamat itu
(misalnya `https://paketjajan.com`) di file `PaketJajanPrint.txt` di folder yang sama dengan exe, satu alamat per baris.
