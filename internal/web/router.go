package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"simpur-melayani/internal/config"
	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
	"simpur-melayani/internal/service"
)

// Server menampung seluruh dependency HTTP, template terkompilasi, dan rate limiter.
type Server struct {
	cfg       config.Config
	authSvc   *service.AuthService
	appSvc    *service.AppService
	templates map[string]*template.Template
	authLimit *security.RateLimiter
	handler   http.Handler
}

// BaseView adalah data umum yang selalu tersedia di layout.html.
type BaseView struct {
	Title             string
	ActiveNav         string
	IsApplicationPage bool
	User              *domain.User
	CSRFToken         string
	DemoMode          bool
	Flash             *FlashMessage
	CurrentYear       int
	MaxUploadMB       int64
}

var wibTZ = time.FixedZone("WIB", 7*3600)

// NewServer menginisialisasi template SSR (auto-escaped) dan mendaftarkan seluruh route.
func NewServer(cfg config.Config, authSvc *service.AuthService, appSvc *service.AppService) (*Server, error) {
	tmpls, err := parseTemplates()
	if err != nil {
		return nil, err
	}

	s := &Server{
		cfg:       cfg,
		authSvc:   authSvc,
		appSvc:    appSvc,
		templates: tmpls,
		authLimit: security.NewRateLimiter(10, 15*time.Minute),
	}

	mux := http.NewServeMux()

	// Static assets embedded (//go:embed)
	staticSub, err := fs.Sub(AssetsFS, "static")
	if err != nil {
		return nil, err
	}
	staticFS := http.FileServer(http.FS(staticSub))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		staticFS.ServeHTTP(w, r)
	})))

	// Healthcheck (untuk Docker / monitoring)
	mux.HandleFunc("GET /healthz", s.handleHealthz)

	// Publik (tanpa login — FR-05 & pelacakan tiket UU PDP)
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /tentang", s.handleAbout)
	mux.HandleFunc("GET /layanan/{code}", s.handleServiceDetail)
	mux.HandleFunc("GET /lacak", s.handlePublicTrack)

	// Autentikasi
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /login", s.handleLoginSubmit)
	mux.HandleFunc("GET /register", s.handleRegisterPage)
	mux.HandleFunc("POST /register", s.handleRegisterSubmit)
	mux.HandleFunc("POST /logout", s.handleLogout)

	// Warga (PRD Screen 02 & Screen 03 — RBAC resident)
	mux.HandleFunc("GET /pengajuan", s.requireResident(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/pengajuan/SKU", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /pengajuan/{code}", s.requireResident(s.handleNewApplicationPage))
	mux.HandleFunc("POST /pengajuan/{code}", s.requireResident(s.handleNewApplicationSubmit))
	mux.HandleFunc("GET /pengajuan/{id}/edit", s.requireResident(s.handleEditApplicationPage))
	mux.HandleFunc("POST /pengajuan/{id}/edit", s.requireResident(s.handleEditApplicationSubmit))
	mux.HandleFunc("GET /riwayat", s.requireResident(s.handleResidentTracking))
	mux.HandleFunc("GET /riwayat/{id}", s.requireResident(s.handleResidentDetail))

	// Unduh lampiran privat (cek kepemilikan: pemilik ATAU perangkat desa)
	mux.HandleFunc("GET /lampiran/{id}", s.requireAuth(s.handleDownloadAttachment))

	// Perangkat Desa (PRD Screen 04 & Screen 05 — RBAC village_officer)
	mux.HandleFunc("GET /admin", s.requireOfficer(s.handleAdminDashboard))
	mux.HandleFunc("GET /admin/pengajuan/{id}", s.requireOfficer(s.handleAdminVerifyPage))
	mux.HandleFunc("POST /admin/pengajuan/{id}/status", s.requireOfficer(s.handleAdminTransitionStatus))
	mux.HandleFunc("POST /admin/lampiran/{id}/verifikasi", s.requireOfficer(s.handleAdminToggleAttachment))
	mux.HandleFunc("GET /admin/layanan", s.requireOfficer(s.handleAdminServicesPage))
	mux.HandleFunc("POST /admin/layanan/{id}", s.requireOfficer(s.handleAdminServiceUpdate))
	mux.HandleFunc("GET /admin/export.csv", s.requireOfficer(s.handleAdminExportCSV))
	mux.HandleFunc("POST /admin/demo/reset", s.requireOfficer(s.handleAdminDemoReset))

	// Fallback 404 ramah
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.renderError(w, r, http.StatusNotFound, "Halaman Tidak Ditemukan", "Alamat halaman yang Anda buka tidak tersedia di Simpur Melayani.")
	})

	s.handler = s.recoverMiddleware(
		s.loggingMiddleware(
			s.securityHeadersMiddleware(
				s.authAndCSRFMiddleware(mux),
			),
		),
	)
	return s, nil
}

// Handler mengembalikan root http.Handler (dipakai di main.go dan integration test).
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) newBaseView(w http.ResponseWriter, r *http.Request, title, activeNav string) BaseView {
	return BaseView{
		Title:             title,
		ActiveNav:         activeNav,
		IsApplicationPage: r.URL.Path == "/pengajuan" || strings.HasPrefix(r.URL.Path, "/pengajuan/"),
		User:              currentUser(r),
		CSRFToken:         currentCSRF(r),
		DemoMode:          s.cfg.DemoMode,
		Flash:             s.popFlash(w, r),
		CurrentYear:       time.Now().In(wibTZ).Year(),
		MaxUploadMB:       s.cfg.MaxUploadBytes / (1024 * 1024),
	}
}

func (s *Server) render(w http.ResponseWriter, statusCode int, page string, data any) {
	tmpl, ok := s.templates[page]
	if !ok {
		log.Printf("[ERROR] template %q tidak ditemukan", page)
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		log.Printf("[ERROR] render template %q: %v", page, err)
		http.Error(w, "Render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	_, _ = buf.WriteTo(w)
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, statusCode int, heading, message string) {
	data := struct {
		BaseView
		Code    int
		Heading string
		Message string
	}{
		BaseView: s.newBaseView(w, r, fmt.Sprintf("%d - %s", statusCode, heading), ""),
		Code:     statusCode,
		Heading:  heading,
		Message:  message,
	}
	s.render(w, statusCode, "error.html", data)
}

// applicationCopy removes the demo qualifier from text shown in the form.
var applicationCopy = strings.NewReplacer(
	" (data simulasi)", "",
	" (simulasi)", "",
	" (Simulasi)", "",
	" simulasi", "",
	" Simulasi", "",
)

func parseTemplates() (map[string]*template.Template, error) {
	funcMap := template.FuncMap{
		"statusClass":     domain.StatusCSSClass,
		"statusDesc":      domain.StatusDescription,
		"stepper":         domain.BuildStepper,
		"applicationCopy": applicationCopy.Replace,
		"allStatuses":     func() []string { return domain.AllStatuses },
		"fmtDateTime": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.In(wibTZ).Format("02 Jan 2006, 15:04") + " WIB"
		},
		"fmtDateTimePtr": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "-"
			}
			return t.In(wibTZ).Format("02 Jan 2006, 15:04") + " WIB"
		},
		"fmtDate": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.In(wibTZ).Format("02 Jan 2006")
		},
		"fmtSize": func(b int64) string {
			if b < 1024 {
				return fmt.Sprintf("%d B", b)
			}
			if b < 1024*1024 {
				return fmt.Sprintf("%d KB", (b+512)/1024)
			}
			return fmt.Sprintf("%.2f MB", float64(b)/(1024*1024))
		},
		"joinLines": func(items []string) string {
			return strings.Join(items, "\n")
		},
		"mapGet": func(m map[string]string, k string) string {
			if m == nil {
				return ""
			}
			return m[k]
		},
		"roleLabel": func(role string) string {
			if role == domain.RoleVillageOfficer {
				return "Perangkat Desa"
			}
			return "Warga"
		},
		"countVerified": func(atts []domain.Attachment) int {
			c := 0
			for _, a := range atts {
				if a.Verified {
					c++
				}
			}
			return c
		},
		"attBySlot": func(atts []domain.Attachment, slotKey string) *domain.Attachment {
			for i := range atts {
				if atts[i].SlotKey == slotKey {
					return &atts[i]
				}
			}
			return nil
		},
	}

	pages := []string{
		"home.html",
		"about.html",
		"service_detail.html",
		"login.html",
		"register.html",
		"track_public.html",
		"application_form.html",
		"tracking.html",
		"tracking_detail.html",
		"admin_dashboard.html",
		"admin_verify.html",
		"admin_services.html",
		"error.html",
	}

	result := make(map[string]*template.Template, len(pages))
	for _, p := range pages {
		t, err := template.New("layout.html").Funcs(funcMap).ParseFS(
			AssetsFS,
			"templates/layout.html",
			"templates/"+p,
		)
		if err != nil {
			return nil, fmt.Errorf("gagal parse template %s: %w", p, err)
		}
		result[p] = t
	}
	return result, nil
}
