package domain

import (
	"errors"
	"time"
)

// Sentinel errors domain & service layer.
var (
	ErrNotFound          = errors.New("data tidak ditemukan")
	ErrForbidden         = errors.New("akses tidak diizinkan")
	ErrUnauthorized      = errors.New("autentikasi diperlukan")
	ErrValidation        = errors.New("data tidak valid")
	ErrInvalidTransition = errors.New("perubahan status tidak diperbolehkan")
	ErrConflict          = errors.New("data sudah terdaftar")
	ErrRateLimited       = errors.New("terlalu banyak percobaan")
)

// Konstanta peran pengguna sesuai PRD Bab 12.1.
const (
	RoleResident       = "resident"
	RoleVillageOfficer = "village_officer"
)

// Konstanta 6 status siklus permohonan sesuai PRD Bab 10.
const (
	StatusDiajukan       = "Diajukan"
	StatusPerluPerbaikan = "Perlu Perbaikan"
	StatusTerverifikasi  = "Terverifikasi"
	StatusDiproses       = "Diproses"
	StatusSiapDiambil    = "Siap Diambil"
	StatusSelesai        = "Selesai"
)

// AllStatuses adalah urutan baku 6 status aplikasi.
var AllStatuses = []string{
	StatusDiajukan,
	StatusPerluPerbaikan,
	StatusTerverifikasi,
	StatusDiproses,
	StatusSiapDiambil,
	StatusSelesai,
}

// User merepresentasikan entitas akun warga atau perangkat desa (PRD 12.1).
type User struct {
	ID           string
	Email        string
	FullName     string
	PasswordHash string
	Role         string
	AreaNote     string
	IsDemo       bool
	CreatedAt    time.Time
}

// IsOfficer bernilai true jika pengguna berperan sebagai perangkat desa.
func (u *User) IsOfficer() bool {
	return u != nil && u.Role == RoleVillageOfficer
}

// IsResident bernilai true jika pengguna berperan sebagai warga.
func (u *User) IsResident() bool {
	return u != nil && u.Role == RoleResident
}

// RoleLabel mengembalikan label peran dalam Bahasa Indonesia.
func (u *User) RoleLabel() string {
	if u == nil {
		return "Pengunjung"
	}
	if u.Role == RoleVillageOfficer {
		return "Perangkat Desa"
	}
	return "Warga"
}

// Session merepresentasikan sesi login server-side di SQLite.
type Session struct {
	ID        string
	TokenHash string
	UserID    string
	CSRFToken string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// FormFieldDef mendefinisikan satu kolom formulir dinamis per jenis surat.
type FormFieldDef struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text, textarea, select, number
	Required    bool     `json:"required"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []string `json:"options,omitempty"`
	FullWidth   bool     `json:"full_width,omitempty"`
}

// AttachmentSlotDef mendefinisikan slot unggah dokumen persyaratan per jenis surat.
type AttachmentSlotDef struct {
	Key             string `json:"key"`
	RequirementName string `json:"requirement_name"`
	Required        bool   `json:"required"`
}

// LetterType merepresentasikan jenis layanan surat (PRD 7.1 & 12.2).
type LetterType struct {
	ID              string
	Code            string
	Name            string
	Priority        string // P0 / P1
	PriorityLabel   string
	Description     string
	Usage           string
	Instructions    string
	Requirements    []string
	FormFields      []FormFieldDef
	AttachmentSlots []AttachmentSlotDef
	IsActive        bool
	SortOrder       int
	UpdatedAt       time.Time
}

// Application merepresentasikan satu permohonan surat (PRD 12.3).
type Application struct {
	ID                string
	ApplicationNumber string
	UserID            string
	LetterTypeID      string
	FormData          map[string]string
	Purpose           string
	Status            string
	CorrectionNote    string
	SubmittedAt       time.Time
	UpdatedAt         time.Time
	CompletedAt       *time.Time

	// Field gabungan untuk tampilan daftar/detail.
	LetterCode    string
	LetterName    string
	OwnerName     string
	OwnerEmail    string
	ApplicantName string
}

// Attachment merepresentasikan file dokumen yang diunggah secara nyata (PRD 12.4).
type Attachment struct {
	ID              string
	ApplicationID   string
	SlotKey         string
	RequirementName string
	FileName        string // nama asli yang sudah disanitasi
	StoredName      string // nama acak aman di folder privat
	FileType        string // MIME hasil deteksi magic bytes
	FileSize        int64
	Verified        bool
	UploadedAt      time.Time
}

// StatusHistory merepresentasikan audit log perubahan status (PRD 12.5).
type StatusHistory struct {
	ID             string
	ApplicationID  string
	PreviousStatus string
	NewStatus      string
	ChangedBy      string
	ChangedByName  string
	ChangedByRole  string
	Note           string
	CreatedAt      time.Time
}

// ApplicationStats menyimpan statistik pengajuan yang dihitung dinamis dari DB.
type ApplicationStats struct {
	Total          int
	Diajukan       int
	PerluPerbaikan int
	Terverifikasi  int
	Diproses       int
	SiapDiambil    int
	Selesai        int
}

// CountByStatus mengambil jumlah pengajuan untuk nama status tertentu.
func (s ApplicationStats) CountByStatus(st string) int {
	switch st {
	case StatusDiajukan:
		return s.Diajukan
	case StatusPerluPerbaikan:
		return s.PerluPerbaikan
	case StatusTerverifikasi:
		return s.Terverifikasi
	case StatusDiproses:
		return s.Diproses
	case StatusSiapDiambil:
		return s.SiapDiambil
	case StatusSelesai:
		return s.Selesai
	default:
		return s.Total
	}
}

// ApplicationFilter dipakai untuk pencarian dan filter pada daftar warga & dasbor desa.
type ApplicationFilter struct {
	UserID       string // diisi jika memfilter milik warga tertentu
	Status       string
	LetterTypeID string
	Query        string
}

// PublicTicketStatus adalah DTO minimisasi data (UU PDP) untuk pelacakan tiket publik.
type PublicTicketStatus struct {
	ApplicationNumber string
	LetterCode        string
	LetterName        string
	Status            string
	StatusDescription string
	SubmittedAt       time.Time
	UpdatedAt         time.Time
	CompletedAt       *time.Time
}

// FieldErrors membawa pesan validasi per field form.
type FieldErrors map[string]string

func (fe FieldErrors) Error() string {
	return "terdapat kolom formulir yang belum valid atau belum lengkap"
}

func (fe FieldErrors) HasAny() bool {
	return len(fe) > 0
}
