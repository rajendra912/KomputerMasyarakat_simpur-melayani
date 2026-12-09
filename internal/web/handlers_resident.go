package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/service"
)

type applicationFormView struct {
	BaseView
	IsEdit              bool
	LetterType          domain.LetterType
	ActiveLetterTypes   []domain.LetterType
	EditingApp          *domain.Application
	ExistingAttachments []domain.Attachment
	Values              map[string]string
	Purpose             string
	RevisionNote        string
	FieldErrors         map[string]string
	ErrorMsg            string
	MaxUploadBytes      int64
}

// Screen 02 — Formulir Pengajuan Baru (GET /pengajuan/{code}).
func (s *Server) handleNewApplicationPage(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	code := r.PathValue("code")

	lt, err := s.appSvc.GetLetterTypeByCode(r.Context(), code)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Layanan Tidak Ditemukan", "Jenis surat yang diminta tidak tersedia.")
			return
		}
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Formulir", "Terjadi kesalahan saat menyiapkan formulir.")
		return
	}
	if !lt.IsActive {
		s.renderError(w, r, http.StatusBadRequest, "Layanan Sedang Ditutup", fmt.Sprintf("Layanan %s saat ini dinonaktifkan sementara oleh perangkat desa.", lt.Name))
		return
	}

	activeTypes, _ := s.appSvc.ListLetterTypes(r.Context(), true)
	applicantName := user.FullName
	if user.IsDemo {
		applicantName = applicationCopy.Replace(applicantName)
	}
	values := map[string]string{
		"applicant_name": applicantName,
	}

	s.render(w, http.StatusOK, "application_form.html", applicationFormView{
		BaseView:          s.newBaseView(w, r, "Ajukan "+lt.Name+" — Simpur Melayani", "apply"),
		IsEdit:            false,
		LetterType:        *lt,
		ActiveLetterTypes: activeTypes,
		Values:            values,
		MaxUploadBytes:    s.cfg.MaxUploadBytes,
	})
}

// Screen 02 — Submit Pengajuan Baru (POST /pengajuan/{code}).
func (s *Server) handleNewApplicationSubmit(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	code := r.PathValue("code")

	lt, err := s.appSvc.GetLetterTypeByCode(r.Context(), code)
	if err != nil {
		s.renderError(w, r, http.StatusNotFound, "Layanan Tidak Ditemukan", "Jenis surat tidak tersedia.")
		return
	}

	rawFields := extractDynamicFields(r, *lt)
	purpose := r.FormValue("purpose")
	uploads, uploadErrs := extractMultipartUploads(r, *lt, s.cfg.MaxUploadBytes)

	if len(uploadErrs) > 0 {
		activeTypes, _ := s.appSvc.ListLetterTypes(r.Context(), true)
		s.render(w, http.StatusUnprocessableEntity, "application_form.html", applicationFormView{
			BaseView:          s.newBaseView(w, r, "Ajukan "+lt.Name+" — Simpur Melayani", "apply"),
			IsEdit:            false,
			LetterType:        *lt,
			ActiveLetterTypes: activeTypes,
			Values:            rawFields,
			Purpose:           purpose,
			FieldErrors:       uploadErrs,
			ErrorMsg:          "Gagal membaca berkas yang diunggah. Periksa ukuran dan format file.",
			MaxUploadBytes:    s.cfg.MaxUploadBytes,
		})
		return
	}

	app, fieldErrs, err := s.appSvc.CreateApplication(r.Context(), user, lt.Code, rawFields, purpose, uploads)
	if err != nil {
		if errors.Is(err, domain.ErrValidation) && fieldErrs != nil {
			activeTypes, _ := s.appSvc.ListLetterTypes(r.Context(), true)
			s.render(w, http.StatusUnprocessableEntity, "application_form.html", applicationFormView{
				BaseView:          s.newBaseView(w, r, "Ajukan "+lt.Name+" — Simpur Melayani", "apply"),
				IsEdit:            false,
				LetterType:        *lt,
				ActiveLetterTypes: activeTypes,
				Values:            rawFields,
				Purpose:           purpose,
				FieldErrors:       fieldErrs,
				ErrorMsg:          "Lengkapi semua kolom wajib dan unggah berkas PDF, JPG, atau PNG yang valid.",
				MaxUploadBytes:    s.cfg.MaxUploadBytes,
			})
			return
		}
		s.renderError(w, r, http.StatusBadRequest, "Pengajuan Gagal", err.Error())
		return
	}

	s.setFlash(w, "success", fmt.Sprintf("Pengajuan berhasil dikirim! Nomor pengajuan Anda: %s (Status: Diajukan).", app.ApplicationNumber))
	http.Redirect(w, r, "/riwayat/"+app.ID, http.StatusSeeOther)
}

// Screen 02 Mode Perbaikan — GET /pengajuan/{id}/edit (FR-28, BR-05).
func (s *Server) handleEditApplicationPage(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	appID := r.PathValue("id")

	detail, err := s.appSvc.GetApplicationDetail(r.Context(), user, appID)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			s.renderError(w, r, http.StatusForbidden, "Akses Ditolak", "Anda hanya dapat memperbaiki pengajuan milik akun Anda.")
			return
		}
		s.renderError(w, r, http.StatusNotFound, "Pengajuan Tidak Ditemukan", "Data permohonan tidak tersedia.")
		return
	}

	if detail.Application.Status != domain.StatusPerluPerbaikan {
		s.setFlash(w, "warning", fmt.Sprintf("Pengajuan %s berstatus %s dan hanya dapat diedit saat berstatus Perlu Perbaikan.", detail.Application.ApplicationNumber, detail.Application.Status))
		http.Redirect(w, r, "/riwayat/"+detail.Application.ID, http.StatusSeeOther)
		return
	}

	s.render(w, http.StatusOK, "application_form.html", applicationFormView{
		BaseView:            s.newBaseView(w, r, "Perbaiki "+detail.Application.ApplicationNumber+" — Simpur Melayani", "tracking"),
		IsEdit:              true,
		LetterType:          detail.LetterType,
		EditingApp:          &detail.Application,
		ExistingAttachments: detail.Attachments,
		Values:              detail.Application.FormData,
		Purpose:             detail.Application.Purpose,
		MaxUploadBytes:      s.cfg.MaxUploadBytes,
	})
}

// Screen 02 Mode Perbaikan — POST /pengajuan/{id}/edit (BR-07, AC-07).
func (s *Server) handleEditApplicationSubmit(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	appID := r.PathValue("id")

	detail, err := s.appSvc.GetApplicationDetail(r.Context(), user, appID)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			s.renderError(w, r, http.StatusForbidden, "Akses Ditolak", "Anda tidak memiliki izin mengubah pengajuan ini.")
			return
		}
		s.renderError(w, r, http.StatusNotFound, "Pengajuan Tidak Ditemukan", "Data permohonan tidak tersedia.")
		return
	}

	rawFields := extractDynamicFields(r, detail.LetterType)
	purpose := r.FormValue("purpose")
	revisionNote := r.FormValue("revision_note")
	uploads, uploadErrs := extractMultipartUploads(r, detail.LetterType, s.cfg.MaxUploadBytes)

	if len(uploadErrs) > 0 {
		s.render(w, http.StatusUnprocessableEntity, "application_form.html", applicationFormView{
			BaseView:            s.newBaseView(w, r, "Perbaiki "+detail.Application.ApplicationNumber, "tracking"),
			IsEdit:              true,
			LetterType:          detail.LetterType,
			EditingApp:          &detail.Application,
			ExistingAttachments: detail.Attachments,
			Values:              rawFields,
			Purpose:             purpose,
			RevisionNote:        revisionNote,
			FieldErrors:         uploadErrs,
			ErrorMsg:            "Berkas pengganti tidak valid. Periksa format dan ukuran file.",
			MaxUploadBytes:      s.cfg.MaxUploadBytes,
		})
		return
	}

	updated, fieldErrs, err := s.appSvc.ResubmitApplication(r.Context(), user, appID, rawFields, purpose, revisionNote, uploads)
	if err != nil {
		if errors.Is(err, domain.ErrValidation) && fieldErrs != nil {
			s.render(w, http.StatusUnprocessableEntity, "application_form.html", applicationFormView{
				BaseView:            s.newBaseView(w, r, "Perbaiki "+detail.Application.ApplicationNumber, "tracking"),
				IsEdit:              true,
				LetterType:          detail.LetterType,
				EditingApp:          &detail.Application,
				ExistingAttachments: detail.Attachments,
				Values:              rawFields,
				Purpose:             purpose,
				RevisionNote:        revisionNote,
				FieldErrors:         fieldErrs,
				ErrorMsg:            "Mohon perbaiki kolom yang ditandai merah sebelum mengirim ulang.",
				MaxUploadBytes:      s.cfg.MaxUploadBytes,
			})
			return
		}
		s.setFlash(w, "error", err.Error())
		http.Redirect(w, r, "/riwayat/"+appID, http.StatusSeeOther)
		return
	}

	s.setFlash(w, "success", fmt.Sprintf("Pengajuan %s berhasil diperbaiki & dikirim ulang dengan nomor yang sama (Status: Diajukan).", updated.ApplicationNumber))
	http.Redirect(w, r, "/riwayat/"+updated.ID, http.StatusSeeOther)
}

// Screen 03 — Riwayat & Status Pengajuan Warga (GET /riwayat, BR-04 / AC-14).
func (s *Server) handleResidentTracking(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter == "" {
		statusFilter = "ALL"
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))

	apps, stats, err := s.appSvc.ListResidentApplications(r.Context(), user, statusFilter, query)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Riwayat", "Tidak dapat membaca daftar pengajuan Anda.")
		return
	}

	data := struct {
		BaseView
		Applications []domain.Application
		Stats        domain.ApplicationStats
		StatusFilter string
		Query        string
	}{
		BaseView:     s.newBaseView(w, r, "Riwayat Pengajuan Saya — Simpur Melayani", "tracking"),
		Applications: apps,
		Stats:        stats,
		StatusFilter: statusFilter,
		Query:        query,
	}
	s.render(w, http.StatusOK, "tracking.html", data)
}

// Screen 03 Detail — GET /riwayat/{id} (isolasi kepemilikan ketat AC-14).
func (s *Server) handleResidentDetail(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	appID := r.PathValue("id")

	detail, err := s.appSvc.GetApplicationDetail(r.Context(), user, appID)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			s.renderError(w, r, http.StatusForbidden, "Akses Ditolak", "Anda hanya dapat membuka pengajuan milik akun Anda.")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Pengajuan Tidak Ditemukan", "Data permohonan tidak tersedia.")
			return
		}
		s.renderError(w, r, http.StatusInternalServerError, "Gagal Memuat Detail", "Terjadi kesalahan saat membaca detail permohonan.")
		return
	}

	data := struct {
		BaseView
		Detail *service.ApplicationDetail
	}{
		BaseView: s.newBaseView(w, r, detail.Application.ApplicationNumber+" — Detail Pengajuan", "tracking"),
		Detail:   detail,
	}
	s.render(w, http.StatusOK, "tracking_detail.html", data)
}

// Unduh file privat terotorisasi (pemilik ATAU perangkat desa).
func (s *Server) handleDownloadAttachment(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	attID := r.PathValue("id")

	dl, err := s.appSvc.AuthorizeAttachmentDownload(r.Context(), user, attID)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			s.renderError(w, r, http.StatusForbidden, "Akses Dokumen Ditolak", "Anda tidak memiliki izin mengunduh dokumen ini.")
			return
		}
		s.renderError(w, r, http.StatusNotFound, "Dokumen Tidak Ditemukan", "Berkas lampiran tidak ditemukan.")
		return
	}

	w.Header().Set("Content-Type", dl.Attachment.FileType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dl.Attachment.FileName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, dl.DiskPath)
}

func extractDynamicFields(r *http.Request, lt domain.LetterType) map[string]string {
	out := make(map[string]string, len(lt.FormFields))
	for _, f := range lt.FormFields {
		out[f.Key] = r.FormValue("field_" + f.Key)
	}
	return out
}

func extractMultipartUploads(r *http.Request, lt domain.LetterType, maxBytes int64) (map[string]service.UploadedFileInput, map[string]string) {
	uploads := make(map[string]service.UploadedFileInput)
	errs := make(map[string]string)

	for _, slot := range lt.AttachmentSlots {
		file, header, err := r.FormFile("file_" + slot.Key)
		if err != nil {
			if errors.Is(err, http.ErrMissingFile) {
				continue
			}
			errs[slot.Key] = "Gagal membaca file unggahan."
			continue
		}
		func() {
			defer file.Close()
			// Baca maks maxBytes+1 agar bisa mendeteksi file berlebih tanpa memuat file raksasa.
			limited := io.LimitReader(file, maxBytes+1)
			data, readErr := io.ReadAll(limited)
			if readErr != nil {
				errs[slot.Key] = "Gagal membaca isi file."
				return
			}
			if int64(len(data)) > maxBytes {
				errs[slot.Key] = fmt.Sprintf("Ukuran file %q melebihi batas maksimal %d MB.", header.Filename, maxBytes/(1024*1024))
				return
			}
			uploads[slot.Key] = service.UploadedFileInput{
				Filename: header.Filename,
				Data:     data,
			}
		}()
	}

	return uploads, errs
}
