package security

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
)

// ValidatedFile adalah hasil validasi file unggahan (ekstensi, ukuran, dan magic bytes).
type ValidatedFile struct {
	OriginalName string
	StoredName   string
	MIMEType     string
	Size         int64
}

var (
	pdfMagic  = []byte("%PDF-")
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
	pngMagic  = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
)

// ValidateUpload memeriksa ukuran, ekstensi whitelist (PDF/JPG/PNG), dan kecocokan magic bytes.
func ValidateUpload(originalName string, data []byte, maxBytes int64) (ValidatedFile, error) {
	size := int64(len(data))
	if size == 0 {
		return ValidatedFile{}, errors.New("file yang diunggah kosong")
	}
	if size > maxBytes {
		mb := float64(maxBytes) / (1024 * 1024)
		return ValidatedFile{}, fmt.Errorf("ukuran file melebihi batas maksimal %.0f MB", mb)
	}

	cleanName := SanitizeFilename(originalName)
	ext := strings.ToLower(filepath.Ext(cleanName))

	detectedMIME, canonicalExt, ok := sniffAllowedMagic(data)
	if !ok {
		return ValidatedFile{}, errors.New("isi file tidak valid; hanya PDF, JPG, atau PNG asli yang diizinkan")
	}

	// Pastikan ekstensi sesuai dengan isi file sebenarnya (cegah file disamarkan).
	switch canonicalExt {
	case ".pdf":
		if ext != ".pdf" {
			return ValidatedFile{}, errors.New("ekstensi file harus .pdf sesuai isi dokumen PDF")
		}
	case ".jpg":
		if ext != ".jpg" && ext != ".jpeg" {
			return ValidatedFile{}, errors.New("ekstensi file harus .jpg/.jpeg sesuai isi gambar JPEG")
		}
	case ".png":
		if ext != ".png" {
			return ValidatedFile{}, errors.New("ekstensi file harus .png sesuai isi gambar PNG")
		}
	}

	randID, err := RandomHex(16)
	if err != nil {
		return ValidatedFile{}, err
	}

	return ValidatedFile{
		OriginalName: cleanName,
		StoredName:   randID + canonicalExt,
		MIMEType:     detectedMIME,
		Size:         size,
	}, nil
}

func sniffAllowedMagic(data []byte) (mimeType, canonicalExt string, ok bool) {
	if bytes.HasPrefix(data, pdfMagic) {
		return "application/pdf", ".pdf", true
	}
	if bytes.HasPrefix(data, jpegMagic) {
		if sniff := http.DetectContentType(data); sniff == "image/jpeg" {
			return "image/jpeg", ".jpg", true
		}
	}
	if bytes.HasPrefix(data, pngMagic) {
		if sniff := http.DetectContentType(data); sniff == "image/png" {
			return "image/png", ".png", true
		}
	}
	return "", "", false
}

// SanitizeFilename membersihkan path separator, karakter kontrol, dan tanda kutip untuk Content-Disposition.
func SanitizeFilename(name string) string {
	// Normalkan backslash Windows agar filepath.Base aman di Linux/Docker juga.
	normalized := strings.ReplaceAll(name, `\`, "/")
	base := normalized
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 {
		base = normalized[idx+1:]
	}
	base = strings.TrimSpace(base)

	var b strings.Builder
	for _, r := range base {
		if unicode.IsControl(r) || r == '"' || r == ';' || r == '\\' || r == '/' || r == '<' || r == '>' || r == '|' || r == ':' || r == '*' || r == '?' {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Trim(b.String(), ". ")
	if out == "" {
		return "dokumen.pdf"
	}
	if len(out) > 120 {
		ext := filepath.Ext(out)
		stem := strings.TrimSuffix(out, ext)
		if len(stem) > 120-len(ext) {
			stem = stem[:120-len(ext)]
		}
		out = stem + ext
	}
	return out
}

// SafeJoin menggabungkan baseDir dan storedName sambil menjamin tidak keluar dari baseDir (anti path traversal).
func SafeJoin(baseDir, storedName string) (string, error) {
	if storedName == "" || strings.ContainsAny(storedName, `/\`) || strings.Contains(storedName, "..") {
		return "", errors.New("nama file tersimpan tidak valid")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absBase, storedName)
	absTarget, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	prefix := absBase + string(filepath.Separator)
	if !strings.HasPrefix(absTarget, prefix) {
		return "", errors.New("akses path di luar direktori unggahan ditolak")
	}
	return absTarget, nil
}
