package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/service"
	"simpur-melayani/internal/storage"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.appSvc.Ping(r.Context()); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "unhealthy"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// Screen 01 — Beranda & Informasi Layanan (dapat diakses tanpa login — FR-05).
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	types, err := s.appSvc.ListLetterTypes(r.Context(), false)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Layanan", "Tidak dapat membaca daftar layanan surat saat ini.")
		return
	}

	activeCount := 0
	primaryCode := "SKU"
	foundPrimary := false
	for _, lt := range types {
		if lt.IsActive {
			activeCount++
			if lt.Code == "SKU" {
				primaryCode = lt.Code
				foundPrimary = true
			} else if !foundPrimary {
				primaryCode = lt.Code
				foundPrimary = true
			}
		}
	}

	data := struct {
		BaseView
		LetterTypes []domain.LetterType
		ActiveCount int
		PrimaryCode string
	}{
		BaseView:    s.newBaseView(w, r, "Beranda — Simpur Melayani", "home"),
		LetterTypes: types,
		ActiveCount: activeCount,
		PrimaryCode: primaryCode,
	}
	s.render(w, http.StatusOK, "home.html", data)
}

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "about.html", s.newBaseView(w, r, "Tentang Desa Simpur — Simpur Melayani", "about"))
}

// Detail Persyaratan Layanan (publik tanpa login — FR-02, FR-03, FR-05).
func (s *Server) handleServiceDetail(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	lt, err := s.appSvc.GetLetterTypeByCode(r.Context(), code)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Layanan Tidak Ditemukan", "Jenis layanan surat dengan kode tersebut tidak tersedia.")
			return
		}
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Detail", "Terjadi kesalahan saat membaca detail layanan.")
		return
	}

	data := struct {
		BaseView
		LetterType domain.LetterType
	}{
		BaseView:   s.newBaseView(w, r, lt.Name+" — Persyaratan", "home"),
		LetterType: *lt,
	}
	s.render(w, http.StatusOK, "service_detail.html", data)
}

// Pelacakan Status Publik berbasis nomor tiket — minimisasi data sesuai UU PDP (Proposal Bab 4.2).
// Hanya menampilkan nomor tiket, jenis surat, status, dan tanggal update (tanpa nama/dokumen/keperluan).
func (s *Server) handlePublicTrack(w http.ResponseWriter, r *http.Request) {
	ticket := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("nomor")))
	var result *domain.PublicTicketStatus
	var notFound bool

	if ticket != "" {
		dto, err := s.appSvc.GetPublicTicketStatus(r.Context(), ticket)
		if err != nil {
			notFound = true
		} else {
			result = dto
		}
	}

	data := struct {
		BaseView
		Ticket   string
		Result   *domain.PublicTicketStatus
		NotFound bool
	}{
		BaseView: s.newBaseView(w, r, "Lacak Status Tiket — Simpur Melayani", "track"),
		Ticket:   ticket,
		Result:   result,
		NotFound: notFound,
	}
	s.render(w, http.StatusOK, "track_public.html", data)
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if u := currentUser(r); u != nil {
		if u.IsOfficer() {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/riwayat", http.StatusSeeOther)
		}
		return
	}
	next := r.URL.Query().Get("next")
	if !isSafeRedirect(next) {
		next = ""
	}
	s.renderLogin(w, r, http.StatusOK, "", next, "")
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	ipKey := "login:" + clientIP(r)
	if ok, retry := s.authLimit.Allow(ipKey); !ok {
		mins := int(retry.Minutes()) + 1
		s.renderLogin(w, r, http.StatusTooManyRequests, r.FormValue("email"), r.FormValue("next"),
			fmt.Sprintf("Terlalu banyak percobaan masuk. Coba lagi dalam sekitar %d menit.", mins))
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	next := strings.TrimSpace(r.FormValue("next"))
	if !isSafeRedirect(next) {
		next = ""
	}

	res, err := s.authSvc.Login(r.Context(), email, password)
	if err != nil {
		s.renderLogin(w, r, http.StatusUnauthorized, email, next, "Email atau kata sandi tidak cocok.")
		return
	}

	s.authLimit.Reset(ipKey)
	s.setSessionCookie(w, res.RawToken, res.Session.ExpiresAt)
	s.setFlash(w, "success", fmt.Sprintf("Selamat datang, %s.", res.User.FullName))

	if next != "" {
		if res.User.IsOfficer() && strings.HasPrefix(next, "/admin") {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		if res.User.IsResident() && !strings.HasPrefix(next, "/admin") {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
	}
	if res.User.IsOfficer() {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/riwayat", http.StatusSeeOther)
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, code int, email, next, errMsg string) {
	var demos []storage.DemoAccountInfo
	if s.cfg.DemoMode {
		demos = storage.DefaultDemoAccounts
	}
	data := struct {
		BaseView
		Email        string
		Next         string
		ErrorMsg     string
		DemoAccounts []storage.DemoAccountInfo
	}{
		BaseView:     s.newBaseView(w, r, "Masuk — Simpur Melayani", "login"),
		Email:        email,
		Next:         next,
		ErrorMsg:     errMsg,
		DemoAccounts: demos,
	}
	s.render(w, code, "login.html", data)
}

func (s *Server) handleRegisterPage(w http.ResponseWriter, r *http.Request) {
	if currentUser(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderRegister(w, r, http.StatusOK, service.RegisterInput{}, nil, "")
}

func (s *Server) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	ipKey := "reg:" + clientIP(r)
	if ok, retry := s.authLimit.Allow(ipKey); !ok {
		mins := int(retry.Minutes()) + 1
		s.renderRegister(w, r, http.StatusTooManyRequests, service.RegisterInput{
			FullName: r.FormValue("full_name"),
			Email:    r.FormValue("email"),
			AreaNote: r.FormValue("area_note"),
		}, nil, fmt.Sprintf("Terlalu banyak percobaan pendaftaran. Coba lagi dalam sekitar %d menit.", mins))
		return
	}

	in := service.RegisterInput{
		FullName:        r.FormValue("full_name"),
		Email:           r.FormValue("email"),
		Password:        r.FormValue("password"),
		PasswordConfirm: r.FormValue("password_confirm"),
		AreaNote:        r.FormValue("area_note"),
	}

	res, fieldErrs, err := s.authSvc.RegisterResident(r.Context(), in)
	if err != nil {
		status := http.StatusUnprocessableEntity
		msg := "Periksa kembali kolom pendaftaran yang ditandai."
		if errors.Is(err, domain.ErrConflict) {
			status = http.StatusConflict
			msg = "Email tersebut sudah terdaftar."
		} else if !errors.Is(err, domain.ErrValidation) {
			status = http.StatusInternalServerError
			msg = "Gagal membuat akun saat ini. Silakan coba kembali."
		}
		in.Password = ""
		in.PasswordConfirm = ""
		s.renderRegister(w, r, status, in, fieldErrs, msg)
		return
	}

	s.setSessionCookie(w, res.RawToken, res.Session.ExpiresAt)
	s.setFlash(w, "success", "Pendaftaran berhasil! Anda masuk sebagai warga dan siap mengajukan surat.")
	http.Redirect(w, r, "/riwayat", http.StatusSeeOther)
}

func (s *Server) renderRegister(w http.ResponseWriter, r *http.Request, code int, in service.RegisterInput, errs domain.FieldErrors, errMsg string) {
	data := struct {
		BaseView
		Form        service.RegisterInput
		FieldErrors map[string]string
		ErrorMsg    string
	}{
		BaseView:    s.newBaseView(w, r, "Daftar Akun Warga — Simpur Melayani", "register"),
		Form:        in,
		FieldErrors: errs,
		ErrorMsg:    errMsg,
	}
	s.render(w, code, "register.html", data)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.authSvc.Logout(r.Context(), c.Value)
	}
	s.clearSessionCookie(w)
	s.setFlash(w, "info", "Anda telah keluar dari sesi.")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
