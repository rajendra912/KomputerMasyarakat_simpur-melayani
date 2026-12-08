package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
	"simpur-melayani/internal/service"
)

// Screen 04 — Dasbor Perangkat Desa (GET /admin).
func (s *Server) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)

	filter := domain.ApplicationFilter{
		Status:       strings.TrimSpace(r.URL.Query().Get("status")),
		LetterTypeID: strings.TrimSpace(r.URL.Query().Get("jenis")),
		Query:        strings.TrimSpace(r.URL.Query().Get("q")),
	}
	if filter.Status == "" {
		filter.Status = "ALL"
	}
	if filter.LetterTypeID == "" {
		filter.LetterTypeID = "ALL"
	}

	apps, stats, err := s.appSvc.ListAdminApplications(r.Context(), officer, filter)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Dasbor", "Tidak dapat membaca daftar pengajuan.")
		return
	}
	types, _ := s.appSvc.ListLetterTypes(r.Context(), false)

	data := struct {
		BaseView
		Applications []domain.Application
		Stats        domain.ApplicationStats
		LetterTypes  []domain.LetterType
		Filter       domain.ApplicationFilter
		AdminNav     string
	}{
		BaseView:     s.newBaseView(w, r, "Dasbor Perangkat Desa — Simpur Melayani", "admin"),
		Applications: apps,
		Stats:        stats,
		LetterTypes:  types,
		Filter:       filter,
		AdminNav:     "applications",
	}
	s.render(w, http.StatusOK, "admin_dashboard.html", data)
}

// Screen 05 — Detail & Verifikasi Pengajuan (GET /admin/pengajuan/{id}).
func (s *Server) handleAdminVerifyPage(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	appID := r.PathValue("id")

	detail, err := s.appSvc.GetApplicationDetail(r.Context(), officer, appID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Pengajuan Tidak Ditemukan", "Permohonan dengan ID tersebut tidak ada di database.")
			return
		}
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Detail", "Terjadi kesalahan saat membaca permohonan.")
		return
	}

	nextRules := domain.NextTransitions(detail.Application.Status)
	var nextSummary []string
	for _, nr := range nextRules {
		actor := "Perangkat Desa"
		if nr.ActorRole == domain.RoleResident {
			actor = "Warga"
		}
		nextSummary = append(nextSummary, fmt.Sprintf("%s (%s)", nr.To, actor))
	}

	data := struct {
		BaseView
		Detail      *service.ApplicationDetail
		NextSummary string
	}{
		BaseView:    s.newBaseView(w, r, "Verifikasi "+detail.Application.ApplicationNumber+" — Simpur Melayani", "admin"),
		Detail:      detail,
		NextSummary: strings.Join(nextSummary, " / "),
	}
	s.render(w, http.StatusOK, "admin_verify.html", data)
}

// POST /admin/pengajuan/{id}/status — Validasi transisi ketat (BR-06, BR-08, BR-09, BR-11, AC-05..AC-12).
func (s *Server) handleAdminTransitionStatus(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	appID := r.PathValue("id")

	targetStatus := strings.TrimSpace(r.FormValue("target_status"))
	note := r.FormValue("note")
	signedConfirmed := r.FormValue("signed_confirmed") == "1"

	updated, err := s.appSvc.TransitionStatus(r.Context(), officer, appID, targetStatus, note, signedConfirmed)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Pengajuan Tidak Ditemukan", "Permohonan tidak ditemukan.")
			return
		}
		s.setFlash(w, "error", err.Error())
		http.Redirect(w, r, "/admin/pengajuan/"+appID, http.StatusSeeOther)
		return
	}

	s.setFlash(w, "success", fmt.Sprintf("Status %s berhasil diperbarui menjadi %q.", updated.ApplicationNumber, updated.Status))
	http.Redirect(w, r, "/admin/pengajuan/"+appID, http.StatusSeeOther)
}

// POST /admin/lampiran/{id}/verifikasi — Checklist pemeriksaan dokumen (FR-36).
func (s *Server) handleAdminToggleAttachment(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	attID := r.PathValue("id")
	verified := r.FormValue("verified") == "1"

	att, err := s.appSvc.ToggleAttachmentVerified(r.Context(), officer, attID, verified)
	if err != nil {
		s.setFlash(w, "error", err.Error())
		ref := r.FormValue("return_to")
		if isSafeRedirect(ref) {
			http.Redirect(w, r, ref, http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}

	label := "ditandai belum lengkap"
	if att.Verified {
		label = "ditandai lengkap"
	}
	s.setFlash(w, "info", fmt.Sprintf("Dokumen %q %s.", att.RequirementName, label))
	http.Redirect(w, r, "/admin/pengajuan/"+att.ApplicationID, http.StatusSeeOther)
}

// GET /admin/layanan — Kelola informasi & persyaratan surat (FR-06 P1).
func (s *Server) handleAdminServicesPage(w http.ResponseWriter, r *http.Request) {
	types, err := s.appSvc.ListLetterTypes(r.Context(), false)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Layanan", "Tidak dapat membaca data jenis layanan.")
		return
	}

	data := struct {
		BaseView
		LetterTypes []domain.LetterType
		AdminNav    string
	}{
		BaseView:    s.newBaseView(w, r, "Kelola Persyaratan Layanan — Simpur Melayani", "admin"),
		LetterTypes: types,
		AdminNav:    "services",
	}
	s.render(w, http.StatusOK, "admin_services.html", data)
}

// POST /admin/layanan/{id} — Simpan pembaruan persyaratan (FR-06 P1).
func (s *Server) handleAdminServiceUpdate(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	id := r.PathValue("id")

	desc := r.FormValue("description")
	usage := r.FormValue("usage")
	inst := r.FormValue("instructions")
	reqs := strings.Split(strings.ReplaceAll(r.FormValue("requirements"), "\r\n", "\n"), "\n")
	isActive := r.FormValue("is_active") == "1"

	if err := s.appSvc.UpdateLetterType(r.Context(), officer, id, desc, usage, inst, reqs, isActive); err != nil {
		s.setFlash(w, "error", err.Error())
		http.Redirect(w, r, "/admin/layanan", http.StatusSeeOther)
		return
	}

	s.setFlash(w, "success", "Informasi & persyaratan layanan berhasil diperbarui.")
	http.Redirect(w, r, "/admin/layanan", http.StatusSeeOther)
}

// GET /admin/export.csv — Ekspor rekap CSV hasil filter dengan sanitasi formula injection (FR-42 P1).
func (s *Server) handleAdminExportCSV(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	filter := domain.ApplicationFilter{
		Status:       strings.TrimSpace(r.URL.Query().Get("status")),
		LetterTypeID: strings.TrimSpace(r.URL.Query().Get("jenis")),
		Query:        strings.TrimSpace(r.URL.Query().Get("q")),
	}
	apps, _, err := s.appSvc.ListAdminApplications(r.Context(), officer, filter)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Ekspor CSV", "Tidak dapat menyiapkan berkas rekap.")
		return
	}

	filename := fmt.Sprintf("rekap-pengajuan-simpur-%s.csv", time.Now().In(wibTZ).Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "private, no-store")

	// UTF-8 BOM agar Excel di Windows membaca karakter Bahasa Indonesia dengan benar.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"Nomor Pengajuan", "Kode Layanan", "Jenis Surat", "Nama Pemohon",
		"Akun Email", "Keperluan", "Status Terkini", "Diajukan (WIB)",
		"Diperbarui (WIB)", "Selesai (WIB)", "Catatan Perbaikan",
	})
	for _, a := range apps {
		comp := ""
		if a.CompletedAt != nil && !a.CompletedAt.IsZero() {
			comp = a.CompletedAt.In(wibTZ).Format("2006-01-02 15:04")
		}
		_ = cw.Write([]string{
			security.EscapeCSVCell(a.ApplicationNumber),
			security.EscapeCSVCell(a.LetterCode),
			security.EscapeCSVCell(a.LetterName),
			security.EscapeCSVCell(a.ApplicantName),
			security.EscapeCSVCell(a.OwnerEmail),
			security.EscapeCSVCell(a.Purpose),
			security.EscapeCSVCell(a.Status),
			a.SubmittedAt.In(wibTZ).Format("2006-01-02 15:04"),
			a.UpdatedAt.In(wibTZ).Format("2006-01-02 15:04"),
			comp,
			security.EscapeCSVCell(a.CorrectionNote),
		})
	}
	cw.Flush()
}

// POST /admin/demo/reset — Kembalikan seed data uji (aktif hanya saat DEMO_MODE=true).
func (s *Server) handleAdminDemoReset(w http.ResponseWriter, r *http.Request) {
	officer := currentUser(r)
	sess := currentSession(r)
	keepID := ""
	if sess != nil {
		keepID = sess.ID
	}
	if err := s.appSvc.ResetDemoData(r.Context(), officer, keepID); err != nil {
		s.setFlash(w, "error", err.Error())
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	s.setFlash(w, "success", "Data simulasi berhasil dikembalikan ke 6 pengajuan awal & berkas PDF contoh.")
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}
