package security

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("SandiAman123!")
	if err != nil {
		t.Fatalf("HashPassword gagal: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("format hash tak terduga: %s", hash)
	}
	ok, err := VerifyPassword("SandiAman123!", hash)
	if err != nil || !ok {
		t.Fatalf("verifikasi sandi benar gagal: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("SalahPassword!", hash)
	if err != nil || ok {
		t.Fatalf("sandi salah seharusnya ditolak: ok=%v err=%v", ok, err)
	}
	if _, err := HashPassword("pendek"); err == nil {
		t.Fatalf("sandi < 8 karakter seharusnya ditolak")
	}
}

func TestValidateUploadMagicBytes(t *testing.T) {
	const limit = 1024 * 1024

	// PDF valid
	pdf := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	meta, err := ValidateUpload(`C:\Users\fake\..\..\ktp simulasi.pdf`, pdf, limit)
	if err != nil {
		t.Fatalf("PDF valid ditolak: %v", err)
	}
	if meta.MIMEType != "application/pdf" || !strings.HasSuffix(meta.StoredName, ".pdf") {
		t.Errorf("metadata PDF tidak sesuai: %+v", meta)
	}
	if strings.Contains(meta.OriginalName, "..") || strings.ContainsAny(meta.OriginalName, `/\`) {
		t.Errorf("nama file tidak tersanitasi: %q", meta.OriginalName)
	}

	// PNG valid minimal header
	png := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	if _, err := ValidateUpload("foto.png", png, limit); err != nil {
		t.Fatalf("PNG valid ditolak: %v", err)
	}

	// Ekstensi .pdf tetapi isinya HTML/script (spoofing) -> wajib ditolak!
	fakePDF := []byte("<html><script>alert(1)</script></html>")
	if _, err := ValidateUpload("jahat.pdf", fakePDF, limit); err == nil {
		t.Fatalf("HTML yang disamarkan sebagai .pdf seharusnya ditolak")
	}

	// Ekstensi .pdf tetapi isinya PNG -> mismatch wajib ditolak!
	if _, err := ValidateUpload("salah.pdf", png, limit); err == nil {
		t.Fatalf("PNG dengan ekstensi .pdf seharusnya ditolak")
	}

	// Melebihi ukuran batas -> wajib ditolak!
	if _, err := ValidateUpload("besar.pdf", pdf, 5); err == nil {
		t.Fatalf("file melebihi batas seharusnya ditolak")
	}
}

func TestSafeJoinBlocksTraversal(t *testing.T) {
	base := t.TempDir()
	okPath, err := SafeJoin(base, "abc123.pdf")
	if err != nil || !strings.HasPrefix(okPath, filepath.Clean(base)) {
		t.Fatalf("SafeJoin valid gagal: path=%q err=%v", okPath, err)
	}
	for _, bad := range []string{"../secret.txt", `..\secret.txt`, "sub/file.pdf", ""} {
		if _, err := SafeJoin(base, bad); err == nil {
			t.Errorf("SafeJoin seharusnya menolak %q", bad)
		}
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(2, 2*time.Second)
	if ok, _ := rl.Allow("1.2.3.4"); !ok {
		t.Fatal("percobaan 1 seharusnya lolos")
	}
	if ok, _ := rl.Allow("1.2.3.4"); !ok {
		t.Fatal("percobaan 2 seharusnya lolos")
	}
	if ok, _ := rl.Allow("1.2.3.4"); ok {
		t.Fatal("percobaan 3 seharusnya diblokir")
	}
	rl.Reset("1.2.3.4")
	if ok, _ := rl.Allow("1.2.3.4"); !ok {
		t.Fatal("setelah reset seharusnya lolos")
	}
}

func TestEscapeCSVCell(t *testing.T) {
	for _, in := range []string{"=SUM(A1:A2)", "+CMD", "-1+1", "@evil"} {
		out := EscapeCSVCell(in)
		if !strings.HasPrefix(out, "'") {
			t.Errorf("EscapeCSVCell(%q) = %q, harus diawali kutip tunggal", in, out)
		}
	}
	if got := EscapeCSVCell("Warga\nBaru"); got != "Warga Baru" {
		t.Errorf("newline harus dinormalisasi, dapat %q", got)
	}
}
