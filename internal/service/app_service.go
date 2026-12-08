package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
	"simpur-melayani/internal/storage"
)

// UploadedFileInput membawa isi mentah satu file dari form multipart.
type UploadedFileInput struct {
	Filename string
	Data     []byte
}

// AppService mengoordinasikan logika bisnis persuratan, RBAC, dan penyimpanan file privat.
type AppService struct {
	repo           *storage.Repository
	uploadDir      string
	maxUploadBytes int64
	demoMode       bool
}

// NewAppService membuat instance AppService.
func NewAppService(repo *storage.Repository, uploadDir string, maxUploadBytes int64, demoMode bool) *AppService {
	return &AppService{
		repo:           repo,
		uploadDir:      uploadDir,
		maxUploadBytes: maxUploadBytes,
		demoMode:       demoMode,
	}
}

func (s *AppService) Ping(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func (s *AppService) ListLetterTypes(ctx context.Context, activeOnly bool) ([]domain.LetterType, error) {
	return s.repo.ListLetterTypes(ctx, activeOnly)
}

func (s *AppService) GetLetterTypeByCode(ctx context.Context, code string) (*domain.LetterType, error) {
	return s.repo.GetLetterTypeByCode(ctx, code)
}

func (s *AppService) GetLetterTypeByID(ctx context.Context, id string) (*domain.LetterType, error) {
	return s.repo.GetLetterTypeByID(ctx, id)
}

func (s *AppService) GetPublicTicketStatus(ctx context.Context, appNumber string) (*domain.PublicTicketStatus, error) {
	return s.repo.GetPublicTicketStatus(ctx, appNumber)
}

// ApplicationDetail mengelompokkan pengajuan, jenis surat, lampiran, dan audit log status.
type ApplicationDetail struct {
	Application domain.Application
	LetterType  domain.LetterType
	Attachments []domain.Attachment
	History     []domain.StatusHistory
}

// CreateApplication memvalidasi form + file (magic bytes), menyimpan file ke folder privat,
// dan mencatat pengajuan baru + status_history secara atomik.
func (s *AppService) CreateApplication(
	ctx context.Context,
	user *domain.User,
	letterCode string,
	rawFields map[string]string,
	purpose string,
	uploads map[string]UploadedFileInput,
) (*domain.Application, domain.FieldErrors, error) {
	if !user.IsResident() {
		return nil, nil, fmt.Errorf("%w: hanya akun warga yang dapat mengajukan permohonan surat", domain.ErrForbidden)
	}

	lt, err := s.repo.GetLetterTypeByCode(ctx, letterCode)
	if err != nil {
		return nil, nil, err
	}
	if !lt.IsActive {
		return nil, nil, fmt.Errorf("%w: layanan %s sedang tidak tersedia", domain.ErrValidation, lt.Name)
	}

	cleanedFields, fieldErrs := domain.ValidateDynamicForm(*lt, rawFields, purpose)

	type stagedFile struct {
		slot domain.AttachmentSlotDef
		meta security.ValidatedFile
		data []byte
	}
	var staged []stagedFile

	for _, slot := range lt.AttachmentSlots {
		in, ok := uploads[slot.Key]
		if !ok || len(in.Data) == 0 {
			if slot.Required {
				fieldErrs[slot.Key] = fmt.Sprintf("Dokumen %q wajib diunggah (PDF/JPG/PNG, maks. 5 MB).", slot.RequirementName)
			}
			continue
		}
		meta, valErr := security.ValidateUpload(in.Filename, in.Data, s.maxUploadBytes)
		if valErr != nil {
			fieldErrs[slot.Key] = valErr.Error()
			continue
		}
		staged = append(staged, stagedFile{slot: slot, meta: meta, data: in.Data})
	}

	if fieldErrs.HasAny() {
		return nil, fieldErrs, domain.ErrValidation
	}

	if err := os.MkdirAll(s.uploadDir, 0o750); err != nil {
		return nil, nil, fmt.Errorf("gagal menyiapkan direktori unggahan: %w", err)
	}

	now := time.Now().UTC()
	appHex, err := security.RandomHex(10)
	if err != nil {
		return nil, nil, err
	}
	appID := "app-" + appHex

	var writtenPaths []string
	var attachments []domain.Attachment

	cleanupFiles := func() {
		for _, p := range writtenPaths {
			_ = os.Remove(p)
		}
	}

	for _, sf := range staged {
		targetPath, err := security.SafeJoin(s.uploadDir, sf.meta.StoredName)
		if err != nil {
			cleanupFiles()
			return nil, nil, err
		}
		if err := os.WriteFile(targetPath, sf.data, 0o640); err != nil {
			cleanupFiles()
			return nil, nil, fmt.Errorf("gagal menyimpan file unggahan: %w", err)
		}
		writtenPaths = append(writtenPaths, targetPath)

		attHex, err := security.RandomHex(10)
		if err != nil {
			cleanupFiles()
			return nil, nil, err
		}
		attachments = append(attachments, domain.Attachment{
			ID:              "att-" + attHex,
			ApplicationID:   appID,
			SlotKey:         sf.slot.Key,
			RequirementName: sf.slot.RequirementName,
			FileName:        sf.meta.OriginalName,
			StoredName:      sf.meta.StoredName,
			FileType:        sf.meta.MIMEType,
			FileSize:        sf.meta.Size,
			Verified:        false,
			UploadedAt:      now,
		})
	}

	applicantName := strings.TrimSpace(cleanedFields["applicant_name"])
	if applicantName == "" {
		applicantName = user.FullName
	}

	app := &domain.Application{
		ID:            appID,
		UserID:        user.ID,
		LetterTypeID:  lt.ID,
		FormData:      cleanedFields,
		ApplicantName: applicantName,
		Purpose:       strings.TrimSpace(purpose),
		SubmittedAt:   now,
		UpdatedAt:     now,
		LetterCode:    lt.Code,
		LetterName:    lt.Name,
	}

	initNote := fmt.Sprintf("Permohonan %s (%s) dikirim melalui formulir daring.", lt.Name, lt.Code)
	if err := s.repo.CreateApplicationTx(ctx, app, attachments, initNote); err != nil {
		cleanupFiles()
		return nil, nil, err
	}

	return app, nil, nil
}

// ResubmitApplication memperbaiki pengajuan berstatus Perlu Perbaikan dan mengirim ulang
// dengan nomor pengajuan tetap sama (BR-05, BR-07, AC-07). File lama yang tidak diganti tetap dipertahankan.
func (s *AppService) ResubmitApplication(
	ctx context.Context,
	user *domain.User,
	appID string,
	rawFields map[string]string,
	purpose, revisionNote string,
	uploads map[string]UploadedFileInput,
) (*domain.Application, domain.FieldErrors, error) {
	if !user.IsResident() {
		return nil, nil, domain.ErrForbidden
	}

	existing, err := s.repo.GetApplicationByID(ctx, appID)
	if err != nil {
		return nil, nil, err
	}
	if existing.UserID != user.ID {
		return nil, nil, domain.ErrForbidden
	}
	if existing.Status != domain.StatusPerluPerbaikan {
		return nil, nil, fmt.Errorf("%w: pengajuan hanya dapat diperbaiki ketika berstatus Perlu Perbaikan (BR-05)", domain.ErrInvalidTransition)
	}

	lt, err := s.repo.GetLetterTypeByID(ctx, existing.LetterTypeID)
	if err != nil {
		return nil, nil, err
	}

	existingAtts, err := s.repo.ListAttachmentsByAppID(ctx, appID)
	if err != nil {
		return nil, nil, err
	}
	hasExistingSlot := make(map[string]bool, len(existingAtts))
	for _, ea := range existingAtts {
		hasExistingSlot[ea.SlotKey] = true
	}

	cleanedFields, fieldErrs := domain.ValidateDynamicForm(*lt, rawFields, purpose)
	if len(strings.TrimSpace(revisionNote)) > 500 {
		fieldErrs["revision_note"] = "Catatan perbaikan maksimal 500 karakter."
	}

	type stagedFile struct {
		slot domain.AttachmentSlotDef
		meta security.ValidatedFile
		data []byte
	}
	var staged []stagedFile

	for _, slot := range lt.AttachmentSlots {
		in, ok := uploads[slot.Key]
		if !ok || len(in.Data) == 0 {
			if slot.Required && !hasExistingSlot[slot.Key] {
				fieldErrs[slot.Key] = fmt.Sprintf("Dokumen %q wajib diunggah.", slot.RequirementName)
			}
			continue
		}
		meta, valErr := security.ValidateUpload(in.Filename, in.Data, s.maxUploadBytes)
		if valErr != nil {
			fieldErrs[slot.Key] = valErr.Error()
			continue
		}
		staged = append(staged, stagedFile{slot: slot, meta: meta, data: in.Data})
	}

	if fieldErrs.HasAny() {
		return nil, fieldErrs, domain.ErrValidation
	}

	if err := os.MkdirAll(s.uploadDir, 0o750); err != nil {
		return nil, nil, err
	}

	now := time.Now().UTC()
	var writtenPaths []string
	var replaced []domain.Attachment
	cleanupFiles := func() {
		for _, p := range writtenPaths {
			_ = os.Remove(p)
		}
	}

	for _, sf := range staged {
		targetPath, err := security.SafeJoin(s.uploadDir, sf.meta.StoredName)
		if err != nil {
			cleanupFiles()
			return nil, nil, err
		}
		if err := os.WriteFile(targetPath, sf.data, 0o640); err != nil {
			cleanupFiles()
			return nil, nil, err
		}
		writtenPaths = append(writtenPaths, targetPath)

		attHex, err := security.RandomHex(10)
		if err != nil {
			cleanupFiles()
			return nil, nil, err
		}
		replaced = append(replaced, domain.Attachment{
			ID:              "att-" + attHex,
			ApplicationID:   appID,
			SlotKey:         sf.slot.Key,
			RequirementName: sf.slot.RequirementName,
			FileName:        sf.meta.OriginalName,
			StoredName:      sf.meta.StoredName,
			FileType:        sf.meta.MIMEType,
			FileSize:        sf.meta.Size,
			UploadedAt:      now,
		})
	}

	applicantName := strings.TrimSpace(cleanedFields["applicant_name"])
	if applicantName == "" {
		applicantName = user.FullName
	}

	obsolete, updated, err := s.repo.ResubmitApplicationTx(
		ctx, appID, user.ID, cleanedFields, applicantName, strings.TrimSpace(purpose), revisionNote, replaced, now,
	)
	if err != nil {
		cleanupFiles()
		return nil, nil, err
	}

	// Hapus file lama yang sudah digantikan setelah commit DB sukses.
	for _, oldName := range obsolete {
		if p, jErr := security.SafeJoin(s.uploadDir, oldName); jErr == nil {
			_ = os.Remove(p)
		}
	}

	return updated, nil, nil
}

// ListResidentApplications mengembalikan hanya pengajuan milik warga yang sedang login (BR-04 / AC-14).
func (s *AppService) ListResidentApplications(ctx context.Context, user *domain.User, status, query string) ([]domain.Application, domain.ApplicationStats, error) {
	if !user.IsResident() {
		return nil, domain.ApplicationStats{}, domain.ErrForbidden
	}
	apps, err := s.repo.ListApplications(ctx, domain.ApplicationFilter{
		UserID: user.ID,
		Status: status,
		Query:  query,
	})
	if err != nil {
		return nil, domain.ApplicationStats{}, err
	}
	stats, err := s.repo.GetStats(ctx, user.ID)
	if err != nil {
		return nil, domain.ApplicationStats{}, err
	}
	return apps, stats, nil
}

// ListAdminApplications mengembalikan seluruh pengajuan untuk dasbor perangkat desa.
func (s *AppService) ListAdminApplications(ctx context.Context, user *domain.User, filter domain.ApplicationFilter) ([]domain.Application, domain.ApplicationStats, error) {
	if !user.IsOfficer() {
		return nil, domain.ApplicationStats{}, domain.ErrForbidden
	}
	filter.UserID = ""
	apps, err := s.repo.ListApplications(ctx, filter)
	if err != nil {
		return nil, domain.ApplicationStats{}, err
	}
	stats, err := s.repo.GetStats(ctx, "")
	if err != nil {
		return nil, domain.ApplicationStats{}, err
	}
	return apps, stats, nil
}

// GetApplicationDetail memuat detail lengkap dengan pemeriksaan kepemilikan ketat (BR-04).
func (s *AppService) GetApplicationDetail(ctx context.Context, user *domain.User, appID string) (*ApplicationDetail, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	app, err := s.repo.GetApplicationByID(ctx, appID)
	if err != nil {
		return nil, err
	}
	if !user.IsOfficer() && app.UserID != user.ID {
		return nil, domain.ErrForbidden
	}
	lt, err := s.repo.GetLetterTypeByID(ctx, app.LetterTypeID)
	if err != nil {
		return nil, err
	}
	atts, err := s.repo.ListAttachmentsByAppID(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	hist, err := s.repo.ListStatusHistoryByAppID(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	return &ApplicationDetail{
		Application: *app,
		LetterType:  *lt,
		Attachments: atts,
		History:     hist,
	}, nil
}

// TransitionStatus memperbarui status pengajuan oleh perangkat desa dengan state machine ketat.
func (s *AppService) TransitionStatus(ctx context.Context, officer *domain.User, appID, targetStatus, note string, signedConfirmed bool) (*domain.Application, error) {
	if !officer.IsOfficer() {
		return nil, domain.ErrForbidden
	}
	return s.repo.TransitionStatusTx(ctx, appID, officer.ID, officer.Role, targetStatus, note, signedConfirmed, time.Now().UTC())
}

// ToggleAttachmentVerified menandai kelengkapan pemeriksaan satu dokumen persyaratan (FR-36).
func (s *AppService) ToggleAttachmentVerified(ctx context.Context, officer *domain.User, attID string, verified bool) (*domain.Attachment, error) {
	if !officer.IsOfficer() {
		return nil, domain.ErrForbidden
	}
	return s.repo.SetAttachmentVerified(ctx, attID, verified)
}

// AttachmentDownload hasil otorisasi unduhan file privat.
type AttachmentDownload struct {
	Attachment domain.Attachment
	DiskPath   string
}

// AuthorizeAttachmentDownload memvalidasi kepemilikan (warga pemilik atau perangkat desa)
// serta menjamin path berada di dalam folder upload privat (anti path traversal).
func (s *AppService) AuthorizeAttachmentDownload(ctx context.Context, user *domain.User, attID string) (*AttachmentDownload, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	att, err := s.repo.GetAttachmentByID(ctx, attID)
	if err != nil {
		return nil, err
	}
	app, err := s.repo.GetApplicationByID(ctx, att.ApplicationID)
	if err != nil {
		return nil, err
	}
	if !user.IsOfficer() && app.UserID != user.ID {
		return nil, domain.ErrForbidden
	}
	diskPath, err := security.SafeJoin(s.uploadDir, att.StoredName)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if _, err := os.Stat(diskPath); err != nil {
		return nil, domain.ErrNotFound
	}
	return &AttachmentDownload{
		Attachment: *att,
		DiskPath:   diskPath,
	}, nil
}

// UpdateLetterType memperbarui informasi & persyaratan jenis surat (FR-06).
func (s *AppService) UpdateLetterType(ctx context.Context, officer *domain.User, id, description, usage, instructions string, requirements []string, isActive bool) error {
	if !officer.IsOfficer() {
		return domain.ErrForbidden
	}
	desc := strings.TrimSpace(description)
	usg := strings.TrimSpace(usage)
	inst := strings.TrimSpace(instructions)
	var cleanReqs []string
	for _, r := range requirements {
		if t := strings.TrimSpace(r); t != "" {
			cleanReqs = append(cleanReqs, t)
		}
	}
	if desc == "" || usg == "" || inst == "" || len(cleanReqs) == 0 {
		return fmt.Errorf("%w: deskripsi, kegunaan, petunjuk, dan minimal 1 persyaratan wajib diisi", domain.ErrValidation)
	}
	return s.repo.UpdateLetterType(ctx, id, desc, usg, inst, cleanReqs, isActive, time.Now().UTC())
}

// ResetDemoData mengembalikan data uji awal (hanya diizinkan saat DEMO_MODE=true).
func (s *AppService) ResetDemoData(ctx context.Context, officer *domain.User, keepSessionID string) error {
	if !s.demoMode {
		return fmt.Errorf("%w: reset data simulasi dinonaktifkan pada mode produksi", domain.ErrForbidden)
	}
	if !officer.IsOfficer() {
		return domain.ErrForbidden
	}
	return storage.ResetDemoData(ctx, s.repo.DB(), s.uploadDir, keepSessionID)
}
