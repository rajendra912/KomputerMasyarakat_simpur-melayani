package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
)

const (
	sessionCookieName = "simpur_session"
	csrfCookieName    = "simpur_csrf"
	flashCookieName   = "simpur_flash"
)

type ctxKey string

const (
	ctxUserKey    ctxKey = "user"
	ctxSessionKey ctxKey = "session"
	ctxCSRFKey    ctxKey = "csrf"
)

// FlashMessage menampilkan notifikasi sekali baca setelah redirect (PRG pattern).
type FlashMessage struct {
	Type string `json:"type"` // success, error, warning, info
	Text string `json:"text"`
}

func currentUser(r *http.Request) *domain.User {
	u, _ := r.Context().Value(ctxUserKey).(*domain.User)
	return u
}

func currentSession(r *http.Request) *domain.Session {
	s, _ := r.Context().Value(ctxSessionKey).(*domain.Session)
	return s
}

func currentCSRF(r *http.Request) string {
	tok, _ := r.Context().Value(ctxCSRFKey).(string)
	return tok
}

func (s *Server) setFlash(w http.ResponseWriter, kind, text string) {
	raw, err := json.Marshal(FlashMessage{Type: kind, Text: text})
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     flashCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(raw),
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg.SecureCookie,
	})
}

func (s *Server) popFlash(w http.ResponseWriter, r *http.Request) *FlashMessage {
	c, err := r.Cookie(flashCookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	// Hapus cookie segera agar hanya tampil sekali.
	http.SetCookie(w, &http.Cookie{
		Name:     flashCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg.SecureCookie,
	})
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	var fm FlashMessage
	if err := json.Unmarshal(raw, &fm); err != nil || fm.Text == "" {
		return nil
	}
	return &fm
}

func (s *Server) setSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg.SecureCookie,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg.SecureCookie,
	})
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[PANIC] %s %s: %v", r.Method, r.URL.Path, rec)
				s.renderError(w, r, http.StatusInternalServerError, "Terjadi Kesalahan Sistem", "Maaf, terjadi gangguan saat memproses permintaan Anda. Silakan coba kembali.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(code int) {
	sw.status = code
	sw.ResponseWriter.WriteHeader(code)
}

// securityHeadersMiddleware menambahkan header pertahanan dasar & CSP ketat.
func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self' https://fonts.googleapis.com; " +
		"font-src 'self' https://fonts.gstatic.com; " +
		"img-src 'self' data:; " +
		"form-action 'self'; " +
		"base-uri 'self'; " +
		"frame-ancestors 'none'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if s.cfg.SecureCookie {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// authAndCSRFMiddleware memuat sesi dari cookie (jika ada) dan memvalidasi Origin + token CSRF untuk request mutasi.
func (s *Server) authAndCSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		var sess *domain.Session
		var user *domain.User
		if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
			if st, u, authErr := s.authSvc.Authenticate(ctx, c.Value); authErr == nil {
				sess = st
				user = u
				ctx = context.WithValue(ctx, ctxSessionKey, sess)
				ctx = context.WithValue(ctx, ctxUserKey, user)
			} else {
				s.clearSessionCookie(w)
			}
		}

		// Token CSRF: gunakan token sesi di DB jika login; jika tamu gunakan double-submit cookie.
		var expectedCSRF string
		if sess != nil {
			expectedCSRF = sess.CSRFToken
		} else {
			if c, err := r.Cookie(csrfCookieName); err == nil && len(c.Value) >= 20 {
				expectedCSRF = c.Value
			} else if r.Method == http.MethodGet || r.Method == http.MethodHead {
				if tok, err := security.RandomBase64URL(32); err == nil {
					expectedCSRF = tok
					http.SetCookie(w, &http.Cookie{
						Name:     csrfCookieName,
						Value:    tok,
						Path:     "/",
						MaxAge:   int((2 * time.Hour).Seconds()),
						HttpOnly: true,
						SameSite: http.SameSiteLaxMode,
						Secure:   s.cfg.SecureCookie,
					})
				}
			}
		}
		ctx = context.WithValue(ctx, ctxCSRFKey, expectedCSRF)
		r = r.WithContext(ctx)

		// Validasi CSRF pada semua method pengubah state.
		if isStateChanging(r.Method) {
			if !s.isSameOrigin(r) {
				s.renderError(w, r, http.StatusForbidden, "Permintaan Ditolak (CSRF)", "Asal permintaan tidak cocok dengan domain aplikasi. Muat ulang halaman lalu coba kembali.")
				return
			}

			// Batasi ukuran body lebih awal untuk mencegah memory exhaustion.
			ct := r.Header.Get("Content-Type")
			if strings.HasPrefix(ct, "multipart/form-data") {
				maxBody := s.cfg.MaxUploadBytes*4 + (1 << 20)
				r.Body = http.MaxBytesReader(w, r.Body, maxBody)
				if err := r.ParseMultipartForm(8 << 20); err != nil {
					s.renderError(w, r, http.StatusRequestEntityTooLarge, "Ukuran Berkas Terlalu Besar", "Total ukuran formulir & berkas melebihi batas yang diizinkan (maks. 5 MB per file).")
					return
				}
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if err := r.ParseForm(); err != nil {
					s.renderError(w, r, http.StatusBadRequest, "Formulir Tidak Valid", "Gagal membaca data formulir.")
					return
				}
			}

			submitted := r.FormValue("_csrf")
			if submitted == "" {
				submitted = r.Header.Get("X-CSRF-Token")
			}
			if !security.ConstantTimeEqual(expectedCSRF, submitted) {
				s.renderError(w, r, http.StatusForbidden, "Token Keamanan Kedaluwarsa", "Sesi formulir tidak valid atau kedaluwarsa. Kembali, muat ulang halaman, lalu kirim ulang.")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isStateChanging(method string) bool {
	return method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

func (s *Server) isSameOrigin(r *http.Request) bool {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs == "cross-site" {
			return false
		}
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	if s.cfg.TrustedOrigin != "" && strings.EqualFold(strings.TrimRight(origin, "/"), s.cfg.TrustedOrigin) {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			nextPath := r.URL.RequestURI()
			if !isSafeRedirect(nextPath) {
				nextPath = "/"
			}
			http.Redirect(w, r, "/login?next="+url.QueryEscape(nextPath), http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (s *Server) requireResident(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if !u.IsResident() {
			s.renderError(w, r, http.StatusForbidden, "Akses Khusus Warga", "Akun perangkat desa tidak memiliki hak mengajukan surat warga (sesuai matriks hak akses PRD Bab 6).")
			return
		}
		next(w, r)
	})
}

func (s *Server) requireOfficer(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if !u.IsOfficer() {
			s.renderError(w, r, http.StatusForbidden, "Akses Khusus Perangkat Desa", "Halaman ini hanya dapat diakses oleh akun perangkat desa yang berwenang.")
			return
		}
		next(w, r)
	})
}

func isSafeRedirect(target string) bool {
	if target == "" || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.Contains(target, `\`) {
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}
