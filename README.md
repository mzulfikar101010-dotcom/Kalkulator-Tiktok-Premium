# Paket Jajan Print (PaketJajanPrint.exe)

Program kecil untuk Windows yang menghubungkan menu **Print Resi > Print** dengan printer.
Browser tidak boleh langsung menyuruh printer, jadi halaman Print mengirim gambar tiap halaman ke program ini
(`http://127.0.0.1:17777`), lalu program ini yang mengirim ke printer lewat antrean Windows.

- **Thermal label langsung (TSPL)**: untuk printer label seperti Xprinter XP-420B. Ukuran label, jarak, kepekatan, dan kecepatan diatur dari aplikasi.
- **Lewat driver Windows**: untuk semua printer (inkjet, laser, thermal lain).
- Setiap halaman jadi satu job, dan antrean Windows dijaga pendek (default 2 halaman).
- **Cancel print** menghentikan pengiriman dan menghapus job yang masih di antrean Windows.

## Build

```
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w" -o PaketJajanPrint.exe .
```

Di luar Windows, `go build` memakai printer tiruan (backend_fake.go) untuk uji.

## Alamat yang diizinkan

Yang diizinkan: `*.github.io`, file lokal, dan localhost. Kalau aplikasi dibuka dari alamat lain, tulis alamat itu
(misalnya `https://paketjajan.com`) di file `PaketJajanPrint.txt` di folder yang sama dengan exe, satu alamat per baris.
