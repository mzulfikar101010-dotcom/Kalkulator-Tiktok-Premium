//go:build windows

package main

// Akses printer lewat Windows API (winspool.drv dan gdi32.dll), tanpa library tambahan.

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	winspool = syscall.NewLazyDLL("winspool.drv")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pOpenPrinter        = winspool.NewProc("OpenPrinterW")
	pClosePrinter       = winspool.NewProc("ClosePrinter")
	pStartDocPrinter    = winspool.NewProc("StartDocPrinterW")
	pStartPagePrinter   = winspool.NewProc("StartPagePrinter")
	pWritePrinter       = winspool.NewProc("WritePrinter")
	pEndPagePrinter     = winspool.NewProc("EndPagePrinter")
	pEndDocPrinter      = winspool.NewProc("EndDocPrinter")
	pEnumPrinters       = winspool.NewProc("EnumPrintersW")
	pEnumJobs           = winspool.NewProc("EnumJobsW")
	pSetJob             = winspool.NewProc("SetJobW")
	pGetDefaultPrinter  = winspool.NewProc("GetDefaultPrinterW")
	pDocumentProperties = winspool.NewProc("DocumentPropertiesW")

	pCreateDC          = gdi32.NewProc("CreateDCW")
	pDeleteDC          = gdi32.NewProc("DeleteDC")
	pStartDoc          = gdi32.NewProc("StartDocW")
	pEndDoc            = gdi32.NewProc("EndDoc")
	pAbortDoc          = gdi32.NewProc("AbortDoc")
	pStartPage         = gdi32.NewProc("StartPage")
	pEndPage           = gdi32.NewProc("EndPage")
	pStretchDIBits     = gdi32.NewProc("StretchDIBits")
	pGetDeviceCaps     = gdi32.NewProc("GetDeviceCaps")
	pSetStretchBltMode = gdi32.NewProc("SetStretchBltMode")

	pSetConsoleTitle = kernel32.NewProc("SetConsoleTitleW")
)

func setJudulJendela(t string) {
	p, _ := syscall.UTF16PtrFromString(t)
	pSetConsoleTitle.Call(uintptr(unsafe.Pointer(p)))
}

type printerInfo2 struct {
	ServerName, PrinterName, ShareName, PortName, DriverName, Comment, Location, DevMode,
	SepFile, PrintProcessor, Datatype, Parameters, SecurityDescriptor uintptr
	Attributes, Priority, DefaultPriority, StartTime, UntilTime, Status, CJobs, AveragePPM uint32
}

type jobInfo1 struct {
	JobId                                                     uint32
	PrinterName, MachineName, UserName, Document, Datatype, St uintptr
	Status, Priority, Position, TotalPages, PagesPrinted      uint32
	Submitted                                                 [8]uint16
}

type docInfo1 struct{ DocName, OutputFile, Datatype uintptr }

type docInfoW struct {
	CbSize   int32
	DocName  uintptr
	Output   uintptr
	Datatype uintptr
	FwType   uint32
}

type bitmapInfo1 struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
	Colors        [2][4]byte
}

func u16(p uintptr) string {
	if p == 0 {
		return ""
	}
	var s []uint16
	for i := uintptr(0); ; i += 2 {
		c := *(*uint16)(unsafe.Pointer(p + i))
		if c == 0 {
			break
		}
		s = append(s, c)
		if len(s) > 4096 {
			break
		}
	}
	return syscall.UTF16ToString(s)
}

func ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

type winBackend struct{}

func newBackend() Backend { return winBackend{} }

func defaultPrinter() string {
	var n uint32 = 512
	buf := make([]uint16, n)
	r, _, _ := pGetDefaultPrinter.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func openPrinter(name string) (uintptr, error) {
	var h uintptr
	r, _, e := pOpenPrinter.Call(uintptr(unsafe.Pointer(ptr(name))), uintptr(unsafe.Pointer(&h)), 0)
	if r == 0 {
		return 0, fmt.Errorf("printer \"%s\" tidak bisa dibuka: %v", name, e)
	}
	return h, nil
}

func (winBackend) Printers() ([]PrinterInfo, error) {
	const flags = 0x2 | 0x4 // PRINTER_ENUM_LOCAL | PRINTER_ENUM_CONNECTIONS
	var need, n uint32
	pEnumPrinters.Call(flags, 0, 2, 0, 0, uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&n)))
	if need == 0 {
		return nil, nil
	}
	buf := make([]byte, need)
	r, _, e := pEnumPrinters.Call(flags, 0, 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(need), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return nil, e
	}
	def := defaultPrinter()
	sz := unsafe.Sizeof(printerInfo2{})
	out := make([]PrinterInfo, 0, n)
	for i := uintptr(0); i < uintptr(n); i++ {
		p := (*printerInfo2)(unsafe.Pointer(&buf[i*sz]))
		name := u16(p.PrinterName)
		out = append(out, PrinterInfo{Name: name, Default: name == def, Status: p.Status, Teks: statusPrinterTeks(p.Status),
			Jobs: p.CJobs, Port: u16(p.PortName), Driver: u16(p.DriverName)})
	}
	return out, nil
}

func (winBackend) Jobs(printer string) ([]JobInfo, error) {
	h, err := openPrinter(printer)
	if err != nil {
		return nil, err
	}
	defer pClosePrinter.Call(h)
	var need, n uint32
	pEnumJobs.Call(h, 0, 999, 1, 0, 0, uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&n)))
	if need == 0 {
		return nil, nil
	}
	buf := make([]byte, need)
	r, _, e := pEnumJobs.Call(h, 0, 999, 1, uintptr(unsafe.Pointer(&buf[0])), uintptr(need), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return nil, e
	}
	sz := unsafe.Sizeof(jobInfo1{})
	out := make([]JobInfo, 0, n)
	for i := uintptr(0); i < uintptr(n); i++ {
		j := (*jobInfo1)(unsafe.Pointer(&buf[i*sz]))
		out = append(out, JobInfo{ID: j.JobId, Document: u16(j.Document), Status: j.Status, Teks: statusJobTeks(j.Status), User: u16(j.UserName)})
	}
	return out, nil
}

func (winBackend) DeleteJob(printer string, id uint32) error {
	h, err := openPrinter(printer)
	if err != nil {
		return err
	}
	defer pClosePrinter.Call(h)
	const JOB_CONTROL_DELETE = 5
	r, _, e := pSetJob.Call(h, uintptr(id), 0, 0, JOB_CONTROL_DELETE)
	if r == 0 {
		// cadangan: JOB_CONTROL_CANCEL (3) untuk driver lama
		r2, _, _ := pSetJob.Call(h, uintptr(id), 0, 0, 3)
		if r2 == 0 {
			return fmt.Errorf("job %d: %v", id, e)
		}
	}
	return nil
}

// PrintRaw: kirim byte apa adanya (perintah TSPL) ke printer
func (winBackend) PrintRaw(printer, doc string, data []byte) (uint32, error) {
	h, err := openPrinter(printer)
	if err != nil {
		return 0, err
	}
	defer pClosePrinter.Call(h)
	pDoc, pRaw := ptr(doc), ptr("RAW") // disimpan di variabel supaya tidak dibersihkan GC sebelum dibaca Windows
	di := docInfo1{DocName: uintptr(unsafe.Pointer(pDoc)), Datatype: uintptr(unsafe.Pointer(pRaw))}
	job, _, e := pStartDocPrinter.Call(h, 1, uintptr(unsafe.Pointer(&di)))
	runtime.KeepAlive(pDoc)
	runtime.KeepAlive(pRaw)
	if job == 0 {
		return 0, fmt.Errorf("tidak bisa mulai print RAW (%v). Coba mode Driver Windows", e)
	}
	pStartPagePrinter.Call(h)
	var tulis uint32
	r, _, e := pWritePrinter.Call(h, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&tulis)))
	pEndPagePrinter.Call(h)
	pEndDocPrinter.Call(h)
	if r == 0 || int(tulis) != len(data) {
		return uint32(job), fmt.Errorf("data tidak terkirim penuh (%d dari %d byte): %v", tulis, len(data), e)
	}
	return uint32(job), nil
}

// PrintImage: cetak gambar lewat driver Windows (GDI). Ukuran kertas diatur lewat DEVMODE kecuali "pakai kertas dari driver".
func (winBackend) PrintImage(printer, doc string, g *image.Gray, s Settings) (uint32, error) {
	name := ptr(printer)
	var dm []byte
	if h, err := openPrinter(printer); err == nil {
		sz, _, _ := pDocumentProperties.Call(0, h, uintptr(unsafe.Pointer(name)), 0, 0, 0)
		if int32(sz) > 0 {
			dm = make([]byte, int(int32(sz))+1024)
			const DM_OUT_BUFFER, DM_IN_BUFFER = 2, 8
			r, _, _ := pDocumentProperties.Call(0, h, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&dm[0])), 0, DM_OUT_BUFFER)
			if int32(r) < 0 {
				dm = nil
			} else if !s.UseDriverPaper {
				// DEVMODEW: dmFields @72, dmOrientation @76, dmPaperSize @78, dmPaperLength @80, dmPaperWidth @82 (satuan 0,1 mm)
				fields := *(*uint32)(unsafe.Pointer(&dm[72]))
				*(*uint32)(unsafe.Pointer(&dm[72])) = fields | 0x1 | 0x2 | 0x4 | 0x8
				*(*int16)(unsafe.Pointer(&dm[76])) = 1   // portrait
				*(*int16)(unsafe.Pointer(&dm[78])) = 256 // DMPAPER_USER
				*(*int16)(unsafe.Pointer(&dm[80])) = int16(s.HeightMM * 10)
				*(*int16)(unsafe.Pointer(&dm[82])) = int16(s.WidthMM * 10)
				pDocumentProperties.Call(0, h, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&dm[0])), uintptr(unsafe.Pointer(&dm[0])), DM_IN_BUFFER|DM_OUT_BUFFER)
			}
		}
		pClosePrinter.Call(h)
	}
	var pdm uintptr
	if dm != nil {
		pdm = uintptr(unsafe.Pointer(&dm[0]))
	}
	defer runtime.KeepAlive(dm)
	hdc, _, e := pCreateDC.Call(uintptr(unsafe.Pointer(ptr("WINSPOOL"))), uintptr(unsafe.Pointer(name)), 0, pdm)
	if hdc == 0 {
		return 0, fmt.Errorf("tidak bisa membuka printer (%v)", e)
	}
	defer pDeleteDC.Call(hdc)
	pDoc := ptr(doc)
	di := docInfoW{DocName: uintptr(unsafe.Pointer(pDoc))}
	di.CbSize = int32(unsafe.Sizeof(di))
	job, _, e := pStartDoc.Call(hdc, uintptr(unsafe.Pointer(&di)))
	runtime.KeepAlive(pDoc)
	if int32(job) <= 0 {
		return 0, fmt.Errorf("tidak bisa mulai print (%v)", e)
	}
	if r, _, _ := pStartPage.Call(hdc); int32(r) <= 0 {
		pAbortDoc.Call(hdc)
		return 0, errors.New("tidak bisa mulai halaman")
	}
	caps := func(i int) int32 { r, _, _ := pGetDeviceCaps.Call(hdc, uintptr(i)); return int32(r) }
	physW, physH, offX, offY := caps(110), caps(111), caps(112), caps(113)
	if physW <= 0 || physH <= 0 {
		physW, physH, offX, offY = caps(8), caps(10), 0, 0
	}
	w, h := g.Bounds().Dx(), g.Bounds().Dy()
	// gambar dibuat seukuran kertas: pas-kan ke kertas fisik, tetap proporsional, di tengah
	sc := float64(physW) / float64(w)
	if s2 := float64(physH) / float64(h); s2 < sc {
		sc = s2
	}
	dw, dh := int32(float64(w)*sc), int32(float64(h)*sc)
	dx, dy := (physW-dw)/2-offX, (physH-dh)/2-offY
	// DIB 1 bit, baris dari atas (tinggi negatif), tiap baris kelipatan 4 byte
	stride := ((w + 31) / 32) * 4
	bits := make([]byte, stride*h)
	for i := range bits {
		bits[i] = 0xFF
	}
	for y := 0; y < h; y++ {
		off := y * g.Stride
		for x := 0; x < w; x++ {
			if g.Pix[off+x] < 128 {
				bits[y*stride+x>>3] &^= 0x80 >> uint(x&7)
			}
		}
	}
	bi := bitmapInfo1{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 1}
	bi.Size = 40
	bi.Colors[0] = [4]byte{0, 0, 0, 0}
	bi.Colors[1] = [4]byte{255, 255, 255, 0}
	pSetStretchBltMode.Call(hdc, 3) // COLORONCOLOR: tajam untuk hitam putih
	const SRCCOPY = 0x00CC0020
	r, _, e := pStretchDIBits.Call(hdc, uintptr(dx), uintptr(dy), uintptr(dw), uintptr(dh), 0, 0, uintptr(w), uintptr(h),
		uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&bi)), 0, SRCCOPY)
	runtime.KeepAlive(bits)
	runtime.KeepAlive(&bi)
	if int32(r) == 0 || int32(r) == -1 {
		pAbortDoc.Call(hdc)
		return 0, fmt.Errorf("gambar gagal dikirim ke driver (%v)", e)
	}
	pEndPage.Call(hdc)
	pEndDoc.Call(hdc)
	return uint32(job), nil
}
