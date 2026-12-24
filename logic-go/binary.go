package logic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

var binaryFileExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".bmp": true, ".ico": true, ".tif": true, ".tiff": true, ".xcf": true,
	".psd": true, ".pdf": true, ".zip": true, ".gz": true, ".bz2": true,
	".xz": true, ".zst": true, ".tar": true, ".7z": true, ".rar": true,
	".so": true, ".o": true, ".a": true, ".class": true, ".wasm": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
	".mp3": true, ".mp4": true, ".ogg": true, ".wav": true, ".webm": true,
	".mkv": true, ".avi": true, ".mov": true, ".sqlite": true, ".db": true,
}

func binaryFileExt(path string) bool {
	return binaryFileExts[strings.ToLower(filepath.Ext(path))]
}

// binaryFileAt reports whether a workspace file should not be opened as text.
// Known binary extensions are rejected; other large files are sampled for NUL
// bytes so small binary/control fixtures keep their byte-exact text behavior.
func binaryFileAt(full, rel string, size int64) bool {
	if binaryFileExt(rel) {
		return true
	}
	if size <= 64<<10 {
		return false
	}
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, _ := f.Read(buf)
	if n <= 0 {
		return false
	}
	return bytes.IndexByte(buf[:n], 0) >= 0
}

func binaryTextAt(full, rel, text string) bool {
	if binaryFileExt(rel) {
		return true
	}
	if len(text) <= 64<<10 {
		return false
	}
	n := len(text)
	if n > 8192 {
		n = 8192
	}
	return bytes.IndexByte([]byte(text[:n]), 0) >= 0
}
