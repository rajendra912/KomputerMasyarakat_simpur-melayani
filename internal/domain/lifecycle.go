package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// TransitionRule mendefinisikan transisi status sah berdasarkan PRD Bab 10.1.
type TransitionRule struct {
	From      string
	To        string
	ActorRole string
}

// AllowedTransitions adalah daftar satu-satunya perubahan status yang diizinkan (BR-08).
var AllowedTransitions = []TransitionRule{
	{From: StatusDiajukan, To: StatusPerluPerbaikan, ActorRole: RoleVillageOfficer},
	{From: StatusDiajukan, To: StatusTerverifikasi, ActorRole: RoleVillageOfficer},
	{From: StatusPerluPerbaikan, To: StatusDiajukan, ActorRole: RoleResident},
	{From: StatusTerverifikasi, To: StatusDiproses, ActorRole: RoleVillageOfficer},
	{From: StatusDiproses, To: StatusSiapDiambil, ActorRole: RoleVillageOfficer},
	{From: StatusSiapDiambil, To: StatusSelesai, ActorRole: RoleVillageOfficer},
}

// IsValidStatus memastikan string termasuk salah satu dari 6 status baku PRD.
func IsValidStatus(status string) bool {
	return slices.Contains(AllStatuses, status)
}

// CanTransition mengecek apakah transisi from -> to diizinkan bagi actorRole.
func CanTransition(from, to, actorRole string) bool {
	for _, r := range AllowedTransitions {
		if r.From == from && r.To == to && r.ActorRole == actorRole {
			return true
		}
	}
	return false
}

// NextTransitions mengembalikan daftar transisi berikutnya dari status tertentu.
func NextTransitions(from string) []TransitionRule {
	var out []TransitionRule
	for _, r := range AllowedTransitions {
		if r.From == from {
			out = append(out, r)
		}
	}
	return out
}

// ValidateTransition memeriksa aturan BR-06, BR-08, BR-09, dan BR-11 secara ketat.
func ValidateTransition(from, to, actorRole, note string, signedConfirmed bool) error {
	if from == StatusSelesai {
		return fmt.Errorf("%w: pengajuan berstatus Selesai tidak dapat diubah (BR-11)", ErrInvalidTransition)
	}
	if !IsValidStatus(to) {
		return fmt.Errorf("%w: status tujuan %q tidak dikenali", ErrInvalidTransition, to)
	}
	if !CanTransition(from, to, actorRole) {
		return fmt.Errorf("%w: perubahan status dari %q ke %q tidak diperbolehkan (BR-08)", ErrInvalidTransition, from, to)
	}
	trimmed := strings.TrimSpace(note)
	if to == StatusPerluPerbaikan && trimmed == "" {
		return fmt.Errorf("%w: catatan perbaikan wajib diisi saat mengembalikan pengajuan (BR-06)", ErrValidation)
	}
	if len(trimmed) > 1000 {
		return fmt.Errorf("%w: catatan maksimal 1.000 karakter", ErrValidation)
	}
	if to == StatusSiapDiambil && !signedConfirmed {
		return fmt.Errorf("%w: konfirmasi penandatanganan resmi wajib dicentang sebelum status Siap Diambil (BR-09)", ErrValidation)
	}
	return nil
}

// DefaultTransitionNote menyediakan catatan baku bila perangkat tidak mengisi catatan opsional.
func DefaultTransitionNote(targetStatus string) string {
	switch targetStatus {
	case StatusTerverifikasi:
		return "Persyaratan dan dokumen pengajuan telah diperiksa serta dinyatakan lengkap."
	case StatusDiproses:
		return "Surat mulai disiapkan oleh perangkat desa untuk proses penandatanganan resmi."
	case StatusSiapDiambil:
		return "Surat telah disahkan oleh Kepala Desa / pihak berwenang dan siap diambil di Balai Desa Simpur pada jam kerja."
	case StatusSelesai:
		return "Surat fisik telah diserahkan kepada pemohon di Balai Desa Simpur."
	default:
		return fmt.Sprintf("Status diperbarui menjadi %s.", targetStatus)
	}
}

// StatusDescription mengembalikan keterangan ramah warga sesuai PRD Bab 10.
func StatusDescription(status string) string {
	switch status {
	case StatusDiajukan:
		return "Permohonan telah dikirim dan menunggu pemeriksaan perangkat desa."
	case StatusPerluPerbaikan:
		return "Terdapat informasi atau dokumen yang harus diperbaiki oleh pemohon."
	case StatusTerverifikasi:
		return "Persyaratan telah diperiksa dan dinyatakan lengkap."
	case StatusDiproses:
		return "Surat sedang disiapkan oleh perangkat desa untuk pengesahan."
	case StatusSiapDiambil:
		return "Surat telah disahkan dan tersedia untuk diambil di Balai Desa Simpur."
	case StatusSelesai:
		return "Surat telah diserahkan kepada pemohon."
	default:
		return ""
	}
}

// StatusCSSClass memetakan status ke kelas CSS badge (PRD Bab 16.4).
func StatusCSSClass(status string) string {
	switch status {
	case StatusDiajukan:
		return "st-diajukan"
	case StatusPerluPerbaikan:
		return "st-perbaikan"
	case StatusTerverifikasi:
		return "st-terverifikasi"
	case StatusDiproses:
		return "st-diproses"
	case StatusSiapDiambil:
		return "st-siap"
	case StatusSelesai:
		return "st-selesai"
	default:
		return "st-selesai"
	}
}

// StepperNode merepresentasikan satu langkah pada indikator progres 5 tahap.
type StepperNode struct {
	Number int
	Label  string
	State  string // done, current, warn, pending
	Sub    string
}

// BuildStepper menyusun data stepper progres untuk tampilan detail warga & perangkat.
func BuildStepper(currentStatus string) []StepperNode {
	flow := []struct {
		status string
		label  string
	}{
		{StatusDiajukan, "Diajukan"},
		{StatusTerverifikasi, "Terverifikasi"},
		{StatusDiproses, "Diproses"},
		{StatusSiapDiambil, "Siap Diambil"},
		{StatusSelesai, "Selesai"},
	}

	isFix := currentStatus == StatusPerluPerbaikan
	activeIdx := -1
	for i, s := range flow {
		if s.status == currentStatus {
			activeIdx = i
			break
		}
	}

	nodes := make([]StepperNode, 0, len(flow))
	for i, s := range flow {
		node := StepperNode{
			Number: i + 1,
			Label:  s.label,
			State:  "pending",
			Sub:    fmt.Sprintf("Tahap %d", i+1),
		}
		switch {
		case isFix && i == 0:
			node.State = "warn"
			node.Sub = "Perlu Perbaikan"
		case !isFix && activeIdx >= 0 && i < activeIdx:
			node.State = "done"
			node.Sub = "Sudah dilalui"
		case !isFix && i == activeIdx:
			node.State = "current"
			node.Sub = "Saat ini"
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// ValidateDynamicForm memvalidasi field dinamis jenis surat dan kolom keperluan (BR-02).
func ValidateDynamicForm(lt LetterType, values map[string]string, purpose string) (map[string]string, FieldErrors) {
	cleaned := make(map[string]string, len(lt.FormFields))
	errs := make(FieldErrors)

	for _, f := range lt.FormFields {
		v := strings.TrimSpace(values[f.Key])
		cleaned[f.Key] = v

		if f.Required && v == "" {
			errs[f.Key] = fmt.Sprintf("Kolom %q wajib diisi.", f.Label)
			continue
		}
		if len(v) > 500 {
			errs[f.Key] = fmt.Sprintf("Kolom %q maksimal 500 karakter.", f.Label)
			continue
		}
		if f.Type == "number" && v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 50 {
				errs[f.Key] = fmt.Sprintf("Masukkan angka valid (0–50) pada %q.", f.Label)
			}
		}
		if f.Type == "select" && v != "" && len(f.Options) > 0 && !slices.Contains(f.Options, v) {
			errs[f.Key] = fmt.Sprintf("Pilihan pada %q tidak valid.", f.Label)
		}
	}

	p := strings.TrimSpace(purpose)
	if p == "" {
		errs["purpose"] = "Keperluan surat wajib diisi."
	} else if len(p) > 800 {
		errs["purpose"] = "Keperluan surat maksimal 800 karakter."
	}

	return cleaned, errs
}
