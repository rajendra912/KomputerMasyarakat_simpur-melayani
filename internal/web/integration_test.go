package web_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"simpur-melayani/internal/config"
	"simpur-melayani/internal/service"
	"simpur-melayani/internal/storage"
	"simpur-melayani/internal/web"
)

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

type inProcessTransport struct {
	handler http.Handler
}

func (rt inProcessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	clone := req.Clone(req.Context())
	if clone.RemoteAddr == "" {
		clone.RemoteAddr = "127.0.0.1:12345"
	}
	if clone.Host == "" && clone.URL != nil {
		clone.Host = clone.URL.Host
	}
	rt.handler.ServeHTTP(rec, clone)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

type testApp struct {
	URL       string
	handler   http.Handler
	uploadDir string
}

func setupTestServer(t *testing.T) (*testApp, string) {
	t.Helper()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	uploadDir := filepath.Join(tmp, "uploads")

	db, err := storage.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite gagal: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := storage.EnsureSeed(context.Background(), db, uploadDir); err != nil {
		t.Fatalf("EnsureSeed gagal: %v", err)
	}

	cfg := config.Config{
		Addr:           ":0",
		DBPath:         dbPath,
		UploadDir:      uploadDir,
		DemoMode:       true,
		SecureCookie:   false,
		SessionTTL:     2 * time.Hour,
		MaxUploadBytes: 5 * 1024 * 1024,
	}
	repo := storage.NewRepository(db)
	authSvc := service.NewAuthService(repo, cfg.SessionTTL)
	appSvc := service.NewAppService(repo, uploadDir, cfg.MaxUploadBytes, cfg.DemoMode)

	srv, err := web.NewServer(cfg, authSvc, appSvc)
	if err != nil {
		t.Fatalf("NewServer gagal: %v", err)
	}
	return &testApp{
		URL:       "http://simpur.local",
		handler:   srv.Handler(),
		uploadDir: uploadDir,
	}, uploadDir
}

func newClient(t *testing.T, app *testApp) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Jar:       jar,
		Transport: inProcessTransport{handler: app.handler},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func mustExtractCSRF(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if len(m) < 2 {
		t.Fatalf("token CSRF tidak ditemukan di HTML (len=%d)", len(body))
	}
	return m[1]
}

func getBody(t *testing.T, c *http.Client, target string) (int, string, http.Header) {
	t.Helper()
	resp, err := c.Get(target)
	if err != nil {
		t.Fatalf("GET %s gagal: %v", target, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func loginAs(t *testing.T, c *http.Client, baseURL, email, password string) {
	t.Helper()
	code, html, _ := getBody(t, c, baseURL+"/login")
	if code != http.StatusOK {
		t.Fatalf("GET /login = %d", code)
	}
	csrf := mustExtractCSRF(t, html)
	form := url.Values{"_csrf": {csrf}, "email": {email}, "password": {password}}
	resp, err := c.PostForm(baseURL+"/login", form)
	if err != nil {
		t.Fatalf("POST /login gagal: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("login %s gagal status=%d body=%s", email, resp.StatusCode, string(b[:min(200, len(b))]))
	}
}

func TestPublicAboutPage(t *testing.T) {
	ts, _ := setupTestServer(t)
	guest := newClient(t, ts)

	code, body, _ := getBody(t, guest, ts.URL+"/tentang")
	if code != http.StatusOK || !strings.Contains(body, "<h1>Tentang Desa Simpur</h1>") || !strings.Contains(body, "5.817 jiwa") {
		t.Fatalf("profil desa tidak tersedia di /tentang (status %d)", code)
	}
	for _, want := range []string{"8,3 km", "Kecamatan Belik Dalam Angka 2022", "Tentang Simpur Melayani", "warga bisa melihat contoh syarat tanpa login", `href="/#layanan"`, `href="/lacak"`} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman /tentang belum memuat %q", want)
		}
	}
	for _, want := range []string{"Gunung Slamet", "Curug Barong", "Kuda Lumping Jampang Manggung", "nanas dan padi"} {
		if !strings.Contains(body, want) {
			t.Errorf("profil Desa Simpur belum memuat %q", want)
		}
	}
	if strings.Contains(strings.ToLower(body), "prototipe") {
		t.Error("halaman /tentang masih memuat kata prototipe")
	}

	code, body, _ = getBody(t, guest, ts.URL+"/")
	if code != http.StatusOK || !strings.Contains(body, `href="/tentang"`) || strings.Contains(body, "5.817 jiwa") {
		t.Fatalf("beranda seharusnya menautkan profil tanpa menyalin isinya (status %d)", code)
	}
}

func TestPublicServicePagesUseExampleCopy(t *testing.T) {
	ts, _ := setupTestServer(t)
	guest := newClient(t, ts)
	for _, path := range []string{"/", "/tentang", "/lacak", "/login", "/register", "/layanan/SKU", "/layanan/SKD", "/layanan/SKTM", "/layanan/SPN"} {
		t.Run(path, func(t *testing.T) {
			code, body, _ := getBody(t, guest, ts.URL+path)
			if code != http.StatusOK {
				t.Fatalf("status %d", code)
			}
			if strings.Contains(body, "\u2014") {
				t.Error("halaman masih memuat em-dash (—)")
			}
			if strings.Contains(body, "demo-banner") || strings.Contains(body, "Mode Uji") {
				t.Error("banner Mode Uji seharusnya sudah dihapus")
			}
			if path == "/" || strings.HasPrefix(path, "/layanan/") {
				if strings.Contains(strings.ToLower(body), "simulasi") {
					t.Error("masih memuat kata simulasi")
				}
			}
			if strings.HasPrefix(path, "/layanan/") && !strings.Contains(body, "Daftar Persyaratan") {
				t.Error("detail layanan belum memuat daftar persyaratan")
			}
		})
	}
}

func TestEndToEndAcceptanceAndSecurity(t *testing.T) {
	ts, _ := setupTestServer(t)
	guest := newClient(t, ts)

	// 1. Healthcheck & Security Headers
	code, body, hdr := getBody(t, guest, ts.URL+"/healthz")
	if code != 200 || !strings.Contains(body, `"ok"`) {
		t.Fatalf("/healthz gagal: %d %s", code, body)
	}
	if hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("header keamanan hilang: %+v", hdr)
	}

	// 2. AC-01 / FR-05: Beranda & detail persyaratan SKU dapat dilihat tanpa login
	code, body, _ = getBody(t, guest, ts.URL+"/layanan/SKU")
	if code != 200 || !strings.Contains(body, "Surat Keterangan Usaha") {
		t.Fatalf("AC-01 gagal: %d", code)
	}

	// 3. Pelacakan publik UU PDP — menampilkan status TANPA nama pemohon / keperluan / catatan
	code, body, _ = getBody(t, guest, ts.URL+"/lacak?nomor=SM-2026-003")
	if code != 200 || !strings.Contains(body, "Perlu Perbaikan") {
		t.Fatalf("pelacakan publik gagal: %d", code)
	}
	if strings.Contains(body, "Warga 01") || strings.Contains(body, "Siti Contoh") || strings.Contains(body, "kelompok tani") {
		t.Fatalf("pelacakan publik membocorkan data pribadi!")
	}

	// 4. CSRF tanpa token harus ditolak (403)
	resp, err := guest.PostForm(ts.URL+"/login", url.Values{"email": {"warga1@simpur.demo"}, "password": {"WargaDemo123!"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST tanpa CSRF harus 403, dapat %d", resp.StatusCode)
	}

	// 5. Login sebagai Warga 1 -> unggah PDF palsu (spoofed HTML) harus ditolak (422)
	warga1 := newClient(t, ts)
	loginAs(t, warga1, ts.URL, "warga1@simpur.demo", "WargaDemo123!")

	_, formHTML, _ := getBody(t, warga1, ts.URL+"/pengajuan/SKU")
	csrfW1 := mustExtractCSRF(t, formHTML)

	submitSKU := func(idBytes, pendBytes []byte) *http.Response {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("_csrf", csrfW1)
		_ = mw.WriteField("field_applicant_name", "Warga Uji <script>alert(1)</script>")
		_ = mw.WriteField("field_business_name", "Usaha Nanas Uji")
		_ = mw.WriteField("field_business_type", "UMKM Olahan")
		_ = mw.WriteField("field_business_location", "RW 01 Desa Simpur")
		_ = mw.WriteField("purpose", "Pengujian sistem layak uji")

		fw1, _ := mw.CreateFormFile("file_att_identitas", "identitas.pdf")
		_, _ = fw1.Write(idBytes)
		fw2, _ := mw.CreateFormFile("file_att_pendukung", "pendukung.pdf")
		_, _ = fw2.Write(pendBytes)
		_ = mw.Close()

		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pengajuan/SKU", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		r, err := warga1.Do(req)
		if err != nil {
			t.Fatalf("submit SKU gagal: %v", err)
		}
		return r
	}

	badResp := submitSKU([]byte("<html>not a pdf</html>"), []byte("%PDF-1.4\n%%EOF\n"))
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("file HTML yang disamarkan .pdf harus ditolak 422, dapat %d", badResp.StatusCode)
	}

	// 6. AC-02: Kirim SKU dengan PDF asli -> 303 redirect ke /riwayat/{id}
	validPDF := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
	okResp := submitSKU(validPDF, validPDF)
	loc := okResp.Header.Get("Location")
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/riwayat/app-") {
		t.Fatalf("AC-02 gagal: status=%d location=%q", okResp.StatusCode, loc)
	}
	newAppID := strings.TrimPrefix(loc, "/riwayat/")

	// XSS auto-escape check pada halaman detail warga
	code, detailHTML, _ := getBody(t, warga1, ts.URL+loc)
	if code != 200 || strings.Contains(detailHTML, "<script>alert(1)</script>") {
		t.Fatalf("XSS tidak ter-escape di detail warga!")
	}
	if !strings.Contains(detailHTML, "SM-2026-007") {
		t.Fatalf("nomor pengajuan SM-2026-007 tidak muncul")
	}

	// 7. AC-14: Warga 2 TIDAK boleh melihat detail maupun mengunduh lampiran milik Warga 1 (403)
	warga2 := newClient(t, ts)
	loginAs(t, warga2, ts.URL, "warga2@simpur.demo", "WargaDemo123!")
	if st, _, _ := getBody(t, warga2, ts.URL+"/riwayat/"+newAppID); st != http.StatusForbidden {
		t.Fatalf("AC-14 gagal: warga2 akses detail warga1 harus 403, dapat %d", st)
	}
	if st, _, _ := getBody(t, warga2, ts.URL+"/lampiran/att-101"); st != http.StatusForbidden {
		t.Fatalf("unduh lampiran warga1 oleh warga2 harus 403, dapat %d", st)
	}
	// Warga 1 boleh mengunduh lampirannya sendiri (200 application/pdf)
	st, pdfBody, pdfHdr := getBody(t, warga1, ts.URL+"/lampiran/att-101")
	if st != 200 || pdfHdr.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(pdfBody, "%PDF-") {
		t.Fatalf("unduh lampiran oleh pemilik gagal: status=%d ct=%s", st, pdfHdr.Get("Content-Type"))
	}
	// Warga tidak boleh membuka /admin (403)
	if st, _, _ := getBody(t, warga1, ts.URL+"/admin"); st != http.StatusForbidden {
		t.Fatalf("warga akses /admin harus 403, dapat %d", st)
	}

	// 8. Login Perangkat Desa: dilarang mengajukan surat (PRD Bab 6 L128 -> 403)
	admin := newClient(t, ts)
	loginAs(t, admin, ts.URL, "perangkat@simpur.demo", "AdminDemo123!")
	if st, _, _ := getBody(t, admin, ts.URL+"/pengajuan/SKU"); st != http.StatusForbidden {
		t.Fatalf("perangkat desa tidak boleh akses /pengajuan/SKU, dapat %d", st)
	}

	// AC-04: Pengajuan baru muncul di dasbor admin
	code, adminHTML, _ := getBody(t, admin, ts.URL+"/admin")
	if code != 200 || !strings.Contains(adminHTML, "SM-2026-007") {
		t.Fatalf("AC-04 gagal: SM-2026-007 tidak muncul di /admin")
	}
	csrfAdmin := mustExtractCSRF(t, adminHTML)

	postStatus := func(target, note, signed string) {
		v := url.Values{"_csrf": {csrfAdmin}, "target_status": {target}, "note": {note}}
		if signed != "" {
			v.Set("signed_confirmed", signed)
		}
		r, err := admin.PostForm(ts.URL+"/admin/pengajuan/"+newAppID+"/status", v)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}

	// AC-05: Perlu Perbaikan tanpa catatan ditolak (status tetap Diajukan)
	postStatus("Perlu Perbaikan", "   ", "")
	_, vHTML, _ := getBody(t, admin, ts.URL+"/admin/pengajuan/"+newAppID)
	if !strings.Contains(vHTML, "catatan perbaikan wajib diisi") {
		t.Fatalf("AC-05 gagal: pesan error catatan wajib tidak muncul")
	}

	// AC-12: Lompat tahap Diajukan -> Selesai ditolak
	postStatus("Selesai", "", "")
	_, vHTML, _ = getBody(t, admin, ts.URL+"/admin/pengajuan/"+newAppID)
	if !strings.Contains(vHTML, "tidak diperbolehkan") {
		t.Fatalf("AC-12 gagal: lompat tahap tidak ditolak")
	}

	// AC-06 -> AC-07 -> AC-08 -> AC-09 -> AC-10 -> AC-11 -> AC-18
	postStatus("Perlu Perbaikan", "Mohon lengkapi nama jalan simulasi", "")
	_, editHTML, _ := getBody(t, warga1, ts.URL+"/pengajuan/"+newAppID+"/edit")
	if !strings.Contains(editHTML, "Mohon lengkapi nama jalan simulasi") {
		t.Fatalf("AC-06 gagal: catatan perbaikan tidak terlihat warga")
	}

	// Warga 1 kirim ulang tanpa mengganti file -> file lama dipertahankan, nomor tetap SM-2026-007
	var rbuf bytes.Buffer
	rmw := multipart.NewWriter(&rbuf)
	_ = rmw.WriteField("_csrf", csrfW1)
	_ = rmw.WriteField("field_applicant_name", "Warga Uji 01")
	_ = rmw.WriteField("field_business_name", "Usaha Nanas Uji")
	_ = rmw.WriteField("field_business_type", "UMKM Olahan")
	_ = rmw.WriteField("field_business_location", "Jl. Simulasi RW 01 Desa Simpur")
	_ = rmw.WriteField("purpose", "Pengujian sistem layak uji")
	_ = rmw.WriteField("revision_note", "Sudah dilengkapi")
	_ = rmw.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pengajuan/"+newAppID+"/edit", &rbuf)
	req.Header.Set("Content-Type", rmw.FormDataContentType())
	rr, err := warga1.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rr.Body.Close()
	if rr.StatusCode != http.StatusSeeOther {
		t.Fatalf("AC-07 kirim ulang gagal: %d", rr.StatusCode)
	}

	// Admin lanjutkan sampai Selesai
	postStatus("Terverifikasi", "", "")
	postStatus("Diproses", "", "")
	postStatus("Siap Diambil", "", "1")
	postStatus("Selesai", "", "")

	_, finalHTML, _ := getBody(t, admin, ts.URL+"/admin/pengajuan/"+newAppID)
	if !strings.Contains(finalHTML, "Pengajuan berstatus Selesai tidak dapat diubah lagi.") {
		t.Fatalf("AC-11/AC-18 gagal: status akhir read-only tidak tampil")
	}

	// Ekspor CSV (FR-42)
	code, csvBody, csvHdr := getBody(t, admin, ts.URL+"/admin/export.csv")
	if code != 200 || !strings.Contains(csvHdr.Get("Content-Type"), "text/csv") || !strings.Contains(csvBody, "SM-2026-007") {
		t.Fatalf("FR-42 ekspor CSV gagal: %d", code)
	}
}

func TestResidentRegistrationForcesResidentRole(t *testing.T) {
	ts, _ := setupTestServer(t)
	c := newClient(t, ts)

	code, html, _ := getBody(t, c, ts.URL+"/register")
	if code != 200 {
		t.Fatalf("GET /register = %d", code)
	}
	csrf := mustExtractCSRF(t, html)

	// Coba kirim field role=village_officer — server wajib mengabaikan dan memaksa 'resident'.
	resp, err := c.PostForm(ts.URL+"/register", url.Values{
		"_csrf":            {csrf},
		"full_name":        {"Warga Baru Uji"},
		"email":            {"baru@simpur.demo"},
		"area_note":        {"RW 02"},
		"password":         {"PasswordBaru123!"},
		"password_confirm": {"PasswordBaru123!"},
		"role":             {"village_officer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("registrasi gagal: %d", resp.StatusCode)
	}
	if st, _, _ := getBody(t, c, ts.URL+"/admin"); st != http.StatusForbidden {
		t.Fatalf("akun hasil registrasi tidak boleh jadi admin, dapat %d", st)
	}
	// AC-16: Empty state tampil untuk warga baru tanpa pengajuan
	st, trackHTML, _ := getBody(t, c, ts.URL+"/riwayat")
	if st != 200 || !strings.Contains(trackHTML, "Belum Ada Pengajuan Surat") {
		t.Fatalf("AC-16 empty state tidak muncul untuk warga baru: %d", st)
	}
}
