//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

// di luar Windows (uji): selalu tampil di terminal, tanpa pemasangan
const tanpaJendela = false

func persiapan(latar bool) bool { return true }

func folderData() string { return filepath.Join(os.TempDir(), "PaketJajanPrint") }
