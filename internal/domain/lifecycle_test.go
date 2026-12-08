package domain

import (
	"errors"
	"testing"
)

func TestStateMachineStrictTransitions(t *testing.T) {
	// Transisi sah (PRD Bab 10.1)
	valid := []struct {
		from, to, role, note string
		signed               bool
	}{
		{StatusDiajukan, StatusPerluPerbaikan, RoleVillageOfficer, "Lengkapi RW", false},
		{StatusDiajukan, StatusTerverifikasi, RoleVillageOfficer, "", false},
		{StatusPerluPerbaikan, StatusDiajukan, RoleResident, "", false},
		{StatusTerverifikasi, StatusDiproses, RoleVillageOfficer, "", false},
		{StatusDiproses, StatusSiapDiambil, RoleVillageOfficer, "", true},
		{StatusSiapDiambil, StatusSelesai, RoleVillageOfficer, "", false},
	}
	for _, tc := range valid {
		if err := ValidateTransition(tc.from, tc.to, tc.role, tc.note, tc.signed); err != nil {
			t.Errorf("diharapkan sah (%s -> %s oleh %s), malah error: %v", tc.from, tc.to, tc.role, err)
		}
	}

	// BR-06 / AC-05: Perlu Perbaikan tanpa catatan wajib ditolak
	if err := ValidateTransition(StatusDiajukan, StatusPerluPerbaikan, RoleVillageOfficer, "   ", false); !errors.Is(err, ErrValidation) {
		t.Errorf("diharapkan ErrValidation untuk catatan kosong, dapat: %v", err)
	}

	// BR-09: Siap Diambil tanpa konfirmasi tanda tangan wajib ditolak
	if err := ValidateTransition(StatusDiproses, StatusSiapDiambil, RoleVillageOfficer, "", false); !errors.Is(err, ErrValidation) {
		t.Errorf("diharapkan ErrValidation saat signedConfirmed=false, dapat: %v", err)
	}

	// BR-08 / AC-12: Lompat tahap & peran salah ditolak
	invalid := []struct {
		from, to, role string
	}{
		{StatusDiajukan, StatusDiproses, RoleVillageOfficer},
		{StatusDiajukan, StatusSiapDiambil, RoleVillageOfficer},
		{StatusDiajukan, StatusSelesai, RoleVillageOfficer},
		{StatusTerverifikasi, StatusSelesai, RoleVillageOfficer},
		{StatusPerluPerbaikan, StatusDiajukan, RoleVillageOfficer},
		{StatusDiajukan, StatusTerverifikasi, RoleResident},
		{StatusSelesai, StatusDiproses, RoleVillageOfficer},
		{StatusSelesai, StatusDiajukan, RoleResident},
	}
	for _, tc := range invalid {
		if err := ValidateTransition(tc.from, tc.to, tc.role, "catatan", true); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("diharapkan ErrInvalidTransition (%s -> %s oleh %s), dapat: %v", tc.from, tc.to, tc.role, err)
		}
	}
}

func TestValidateDynamicForm(t *testing.T) {
	lt := LetterType{
		FormFields: []FormFieldDef{
			{Key: "applicant_name", Label: "Nama", Type: "text", Required: true},
			{Key: "dependents", Label: "Tanggungan", Type: "number", Required: true},
			{Key: "wilayah", Label: "Wilayah", Type: "select", Required: true, Options: []string{"RW 01", "RW 02"}},
		},
	}

	_, errs := ValidateDynamicForm(lt, map[string]string{
		"applicant_name": "  ",
		"dependents":     "-2",
		"wilayah":        "RW 99",
	}, "")
	if len(errs) != 4 {
		t.Fatalf("diharapkan 4 error validasi, dapat %d: %+v", len(errs), errs)
	}

	cleaned, errs := ValidateDynamicForm(lt, map[string]string{
		"applicant_name": " Warga Demo ",
		"dependents":     "3",
		"wilayah":        "RW 01",
	}, "Keperluan usaha")
	if errs.HasAny() {
		t.Fatalf("diharapkan valid, dapat error: %+v", errs)
	}
	if cleaned["applicant_name"] != "Warga Demo" {
		t.Errorf("diharapkan trimmed 'Warga Demo', dapat %q", cleaned["applicant_name"])
	}
}
