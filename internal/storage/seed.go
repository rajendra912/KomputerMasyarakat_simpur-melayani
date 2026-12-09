package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
)

// DemoAccountInfo dipakai di halaman login (saat DEMO_MODE=true) dan dokumentasi uji.
type DemoAccountInfo struct {
	Label    string
	Email    string
	Password string
	Role     string
	Summary  string
}

// DefaultDemoAccounts daftar akun simulasi sesuai PRD Bab 19 (2 warga + 1 perangkat desa).
var DefaultDemoAccounts = []DemoAccountInfo{
	{
		Label:    "Warga Simulasi 01 (Siti Contoh)",
		Email:    "warga1@simpur.demo",
		Password: "WargaDemo123!",
		Role:     domain.RoleResident,
		Summary:  "4 pengajuan (Selesai, Siap Diambil, Perlu Perbaikan, Diajukan)",
	},
	{
		Label:    "Warga Simulasi 02 (Budi Contoh)",
		Email:    "warga2@simpur.demo",
		Password: "WargaDemo123!",
		Role:     domain.RoleResident,
		Summary:  "2 pengajuan (Diproses, Terverifikasi) — uji isolasi AC-14",
	},
	{
		Label:    "Perangkat Desa (Admin Demo)",
		Email:    "perangkat@simpur.demo",
		Password: "AdminDemo123!",
		Role:     domain.RoleVillageOfficer,
		Summary:  "Dasbor terpusat, verifikasi berkas, kelola syarat, ekspor CSV",
	},
}

// EnsureSeed mengisi data awal secara idempoten apabila database masih kosong.
func EnsureSeed(ctx context.Context, db *sql.DB, uploadDir string) error {
	if err := os.MkdirAll(uploadDir, 0o750); err != nil {
		return fmt.Errorf("gagal membuat direktori upload %q: %w", uploadDir, err)
	}

	var ltCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM letter_types`).Scan(&ltCount); err != nil {
		return fmt.Errorf("gagal mengecek data letter_types: %w", err)
	}
	if ltCount > 0 {
		return nil
	}

	return seedAll(ctx, db, uploadDir, "")
}

// ResetDemoData mengembalikan seluruh data uji dan file contoh ke kondisi awal PRD Bab 19.
// Sesi admin yang sedang aktif (keepSessionID) dipertahankan agar operator tidak keluar otomatis.
func ResetDemoData(ctx context.Context, db *sql.DB, uploadDir, keepSessionID string) error {
	if err := os.MkdirAll(uploadDir, 0o750); err != nil {
		return fmt.Errorf("gagal menyiapkan direktori upload: %w", err)
	}

	// Bersihkan file unggahan lama di dalam uploadDir.
	entries, err := os.ReadDir(uploadDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				_ = os.Remove(filepath.Join(uploadDir, e.Name()))
			}
		}
	}

	return seedAll(ctx, db, uploadDir, keepSessionID)
}

func seedAll(ctx context.Context, db *sql.DB, uploadDir, keepSessionID string) error {
	wargaHash, err := security.HashPassword("WargaDemo123!")
	if err != nil {
		return err
	}
	adminHash, err := security.HashPassword("AdminDemo123!")
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Hapus data lama dalam urutan menghormati foreign key.
	if _, err := tx.ExecContext(ctx, `DELETE FROM status_history`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM attachments`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM applications`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_sequences`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM letter_types`); err != nil {
		return err
	}
	if keepSessionID != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id <> ?`, keepSessionID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
			return err
		}
	}

	// Pastikan 3 akun demo tersedia (upsert agar sesi admin aktif tetap valid).
	seedUsers := []struct {
		id, email, fullName, hash, role, area, createdAt string
	}{
		{"usr-warga-1", "warga1@simpur.demo", "Warga Simulasi 01 (Siti Contoh)", wargaHash, domain.RoleResident, "RW 01 — Data Simulasi", "2026-12-01T01:00:00Z"},
		{"usr-warga-2", "warga2@simpur.demo", "Warga Simulasi 02 (Budi Contoh)", wargaHash, domain.RoleResident, "RW 03 — Data Simulasi", "2026-12-01T01:05:00Z"},
		{"usr-admin-1", "perangkat@simpur.demo", "Perangkat Desa (Admin Demo)", adminHash, domain.RoleVillageOfficer, "Kasi Pelayanan — Data Simulasi", "2026-12-01T00:30:00Z"},
	}
	// Hapus akun non-demo jika melakukan reset.
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id NOT IN ('usr-warga-1', 'usr-warga-2', 'usr-admin-1')`); err != nil {
		return err
	}
	for _, u := range seedUsers {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO users (id, email, full_name, password_hash, role, area_note, is_demo, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?)
			ON CONFLICT(id) DO UPDATE SET
				email = excluded.email,
				full_name = excluded.full_name,
				password_hash = excluded.password_hash,
				role = excluded.role,
				area_note = excluded.area_note,
				is_demo = 1
		`, u.id, u.email, u.fullName, u.hash, u.role, u.area, u.createdAt)
		if err != nil {
			return fmt.Errorf("gagal seed user %s: %w", u.id, err)
		}
	}

	// 4 Jenis Layanan Surat (PRD Bab 7)
	nowStr := time.Now().UTC().Format(time.RFC3339)
	letterTypes := defaultLetterTypes()
	for _, lt := range letterTypes {
		reqJSON, _ := json.Marshal(lt.Requirements)
		ffJSON, _ := json.Marshal(lt.FormFields)
		attJSON, _ := json.Marshal(lt.AttachmentSlots)
		activeInt := 0
		if lt.IsActive {
			activeInt = 1
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO letter_types (
				id, code, name, priority, priority_label, description, usage_text, instructions,
				requirements_json, form_fields_json, attachment_slots_json, is_active, sort_order, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, lt.ID, lt.Code, lt.Name, lt.Priority, lt.PriorityLabel, lt.Description, lt.Usage, lt.Instructions,
			string(reqJSON), string(ffJSON), string(attJSON), activeInt, lt.SortOrder, nowStr)
		if err != nil {
			return fmt.Errorf("gagal seed letter_type %s: %w", lt.Code, err)
		}
	}

	// 6 Pengajuan awal mencakup SETIAP status PRD (Bab 19)
	type seedApp struct {
		id, num, userID, ltID, applicant, purpose, status, corrNote, submitted, updated, completed string
		formData                                                                                   map[string]string
	}
	apps := []seedApp{
		{
			id: "app-001", num: "SM-2026-001", userID: "usr-warga-1", ltID: "lt-sku",
			applicant: "Warga Simulasi 01 (Siti Contoh)",
			purpose:   "Kelengkapan administrasi pembaruan data usaha mikro (data simulasi).",
			status:    domain.StatusSelesai,
			submitted: "2026-12-02T02:10:00Z", updated: "2026-12-04T03:30:00Z", completed: "2026-12-04T03:30:00Z",
			formData: map[string]string{
				"applicant_name":    "Warga Simulasi 01 (Siti Contoh)",
				"business_name":     "Warung Sembako Harapan (Simulasi)",
				"business_type":     "Perdagangan kebutuhan pokok rumahan",
				"business_location": "Wilayah RW 01, Desa Simpur, Kec. Belik (lokasi simulasi)",
			},
		},
		{
			id: "app-002", num: "SM-2026-002", userID: "usr-warga-1", ltID: "lt-sku",
			applicant: "Warga Simulasi 01 (Siti Contoh)",
			purpose:   "Persyaratan pengajuan dukungan kemitraan pemasaran produk lokal (data simulasi).",
			status:    domain.StatusSiapDiambil,
			submitted: "2026-12-05T01:45:00Z", updated: "2026-12-07T07:20:00Z",
			formData: map[string]string{
				"applicant_name":    "Warga Simulasi 01 (Siti Contoh)",
				"business_name":     "Olahan Nanas Madu Simulasi",
				"business_type":     "Pengolahan makanan ringan UMKM",
				"business_location": "Wilayah RW 01, Desa Simpur, Kec. Belik (lokasi simulasi)",
			},
		},
		{
			id: "app-003", num: "SM-2026-003", userID: "usr-warga-1", ltID: "lt-sku",
			applicant: "Warga Simulasi 01 (Siti Contoh)",
			purpose:   "Keperluan administrasi kelompok tani (data simulasi).",
			status:    domain.StatusPerluPerbaikan,
			corrNote:  "Mohon perjelas jenis usaha (misal: budidaya/pengepul hasil kebun) dan lengkapi keterangan wilayah RW pada lokasi usaha, lalu kirim ulang.",
			submitted: "2026-12-06T06:15:00Z", updated: "2026-12-07T02:05:00Z",
			formData: map[string]string{
				"applicant_name":    "Warga Simulasi 01 (Siti Contoh)",
				"business_name":     "Usaha Kebun Mandiri (Simulasi)",
				"business_type":     "Pertanian",
				"business_location": "Desa Simpur (belum mencantumkan RW)",
			},
		},
		{
			id: "app-004", num: "SM-2026-004", userID: "usr-warga-1", ltID: "lt-skd",
			applicant: "Warga Simulasi 01 (Siti Contoh)",
			purpose:   "Kelengkapan administrasi lamaran pekerjaan (data simulasi).",
			status:    domain.StatusDiajukan,
			submitted: "2026-12-08T03:12:00Z", updated: "2026-12-08T03:12:00Z",
			formData: map[string]string{
				"applicant_name":   "Warga Simulasi 01 (Siti Contoh)",
				"residence_status": "Penduduk Tetap (Simulasi)",
				"duration_stay":    "8 tahun",
				"wilayah":          "RW 01 (Simulasi)",
				"domicile_note":    "Area RW 01, Desa Simpur, Kec. Belik (data simulasi)",
			},
		},
		{
			id: "app-005", num: "SM-2026-005", userID: "usr-warga-2", ltID: "lt-sktm",
			applicant: "Warga Simulasi 02 (Budi Contoh)",
			purpose:   "Pengajuan keringanan biaya pendidikan sekolah (data simulasi).",
			status:    domain.StatusDiproses,
			submitted: "2026-12-06T03:00:00Z", updated: "2026-12-08T01:40:00Z",
			formData: map[string]string{
				"applicant_name": "Warga Simulasi 02 (Budi Contoh)",
				"wilayah":        "RW 03 / Dukuh Krikil (Simulasi)",
				"dependents":     "3",
				"income_bracket": "Rp1.000.000 – Rp2.000.000 (simulasi)",
			},
		},
		{
			id: "app-006", num: "SM-2026-006", userID: "usr-warga-2", ltID: "lt-spn",
			applicant: "Warga Simulasi 02 (Budi Contoh)",
			purpose:   "Berkas pengantar pendaftaran pernikahan ke KUA Kecamatan Belik (data simulasi).",
			status:    domain.StatusTerverifikasi,
			submitted: "2026-12-07T04:25:00Z", updated: "2026-12-08T02:15:00Z",
			formData: map[string]string{
				"applicant_name":  "Warga Simulasi 02 (Budi Contoh)",
				"partner_name":    "Warga Simulasi 05 (Ani Contoh)",
				"marital_status":  "Belum Menikah",
				"kua_destination": "KUA Kecamatan Belik",
			},
		},
	}

	for _, a := range apps {
		fdJSON, _ := json.Marshal(a.formData)
		var comp any
		if a.completed != "" {
			comp = a.completed
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO applications (
				id, application_number, user_id, letter_type_id, form_data_json, applicant_name,
				purpose, status, correction_note, submitted_at, updated_at, completed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, a.id, a.num, a.userID, a.ltID, string(fdJSON), a.applicant, a.purpose, a.status, a.corrNote, a.submitted, a.updated, comp)
		if err != nil {
			return fmt.Errorf("gagal seed application %s: %w", a.num, err)
		}
	}

	// Counter sequence untuk nomor pengajuan unik (BR-01)
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_sequences (seq_key, last_value) VALUES ('SM-2026', 6)`); err != nil {
		return err
	}

	// Lampiran PDF simulasi nyata (bisa benar-benar diunduh & dibuka di PDF viewer!)
	type seedAtt struct {
		id, appID, slotKey, reqName, fileName, storedName, uploadedAt string
		verified                                                      int
	}
	atts := []seedAtt{
		{"att-101", "app-001", "att_identitas", "Dokumen identitas simulasi", "identitas_warga01_simulasi.pdf", "seed_att_101.pdf", "2026-12-02T02:10:00Z", 1},
		{"att-102", "app-001", "att_pendukung", "Dokumen pendukung kependudukan simulasi", "pendukung_warga01_simulasi.pdf", "seed_att_102.pdf", "2026-12-02T02:10:00Z", 1},
		{"att-201", "app-002", "att_identitas", "Dokumen identitas simulasi", "identitas_nanas_simulasi.pdf", "seed_att_201.pdf", "2026-12-05T01:45:00Z", 1},
		{"att-202", "app-002", "att_pendukung", "Dokumen pendukung kependudukan simulasi", "pengantar_rw01_simulasi.pdf", "seed_att_202.pdf", "2026-12-05T01:45:00Z", 1},
		{"att-301", "app-003", "att_identitas", "Dokumen identitas simulasi", "identitas_kebun_simulasi.pdf", "seed_att_301.pdf", "2026-12-06T06:15:00Z", 1},
		{"att-302", "app-003", "att_pendukung", "Dokumen pendukung kependudukan simulasi", "pendukung_kebun_simulasi.pdf", "seed_att_302.pdf", "2026-12-06T06:15:00Z", 0},
		{"att-401", "app-004", "att_identitas", "Dokumen identitas simulasi", "identitas_skd_simulasi.pdf", "seed_att_401.pdf", "2026-12-08T03:12:00Z", 0},
		{"att-402", "app-004", "att_pengantar", "Surat pengantar RT/RW simulasi", "pengantar_skd_simulasi.pdf", "seed_att_402.pdf", "2026-12-08T03:12:00Z", 0},
		{"att-501", "app-005", "att_identitas", "Dokumen identitas simulasi", "identitas_warga02_simulasi.pdf", "seed_att_501.pdf", "2026-12-06T03:00:00Z", 1},
		{"att-502", "app-005", "att_pendukung", "Dokumen pendukung kependudukan simulasi", "dok_keluarga_warga02_simulasi.pdf", "seed_att_502.pdf", "2026-12-06T03:00:00Z", 1},
		{"att-503", "app-005", "att_pengantar", "Surat pengantar RT/RW simulasi", "pengantar_rw03_simulasi.pdf", "seed_att_503.pdf", "2026-12-06T03:00:00Z", 1},
		{"att-601", "app-006", "att_identitas", "Dokumen identitas calon mempelai simulasi", "identitas_calon_simulasi.pdf", "seed_att_601.pdf", "2026-12-07T04:25:00Z", 1},
		{"att-602", "app-006", "att_pendukung", "Dokumen pendukung kependudukan simulasi", "pendukung_nikah_simulasi.pdf", "seed_att_602.pdf", "2026-12-07T04:25:00Z", 1},
		{"att-603", "app-006", "att_pengantar", "Surat pengantar RT/RW simulasi", "pengantar_nikah_rw03_simulasi.pdf", "seed_att_603.pdf", "2026-12-07T04:25:00Z", 1},
	}

	for _, at := range atts {
		pdfBytes := buildSamplePDF(
			"SIMPUR MELAYANI - DOKUMEN SIMULASI UJI",
			fmt.Sprintf("Berkas: %s | ID Pengajuan: %s | File: %s", at.reqName, at.appID, at.fileName),
			"CATATAN: Ini adalah berkas PDF contoh untuk pengujian sistem (bukan dokumen pribadi warga).",
		)
		targetPath, err := security.SafeJoin(uploadDir, at.storedName)
		if err != nil {
			return err
		}
		if err := os.WriteFile(targetPath, pdfBytes, 0o640); err != nil {
			return fmt.Errorf("gagal menulis file contoh %s: %w", at.storedName, err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO attachments (
				id, application_id, slot_key, requirement_name, file_name, stored_name,
				file_type, file_size, verified, uploaded_at
			) VALUES (?, ?, ?, ?, ?, ?, 'application/pdf', ?, ?, ?)
		`, at.id, at.appID, at.slotKey, at.reqName, at.fileName, at.storedName, len(pdfBytes), at.verified, at.uploadedAt)
		if err != nil {
			return fmt.Errorf("gagal seed attachment %s: %w", at.id, err)
		}
	}

	// Riwayat perubahan status (audit log konsisten)
	type seedHist struct {
		id, appID, prev, next, changedBy, note, createdAt string
	}
	history := []seedHist{
		{"sh-101", "app-001", "", domain.StatusDiajukan, "usr-warga-1", "Permohonan SKU dikirim melalui formulir daring.", "2026-12-02T02:10:00Z"},
		{"sh-102", "app-001", domain.StatusDiajukan, domain.StatusTerverifikasi, "usr-admin-1", "Data usaha dan dokumen simulasi lengkap.", "2026-12-02T04:20:00Z"},
		{"sh-103", "app-001", domain.StatusTerverifikasi, domain.StatusDiproses, "usr-admin-1", "Draf surat dicetak dan diajukan untuk penandatanganan Kepala Desa.", "2026-12-03T01:30:00Z"},
		{"sh-104", "app-001", domain.StatusDiproses, domain.StatusSiapDiambil, "usr-admin-1", "Surat telah ditandatangani Kepala Desa dan tersedia di loket pelayanan Balai Desa Simpur.", "2026-12-03T06:45:00Z"},
		{"sh-105", "app-001", domain.StatusSiapDiambil, domain.StatusSelesai, "usr-admin-1", "Surat fisik telah diserahkan kepada pemohon di Balai Desa.", "2026-12-04T03:30:00Z"},

		{"sh-201", "app-002", "", domain.StatusDiajukan, "usr-warga-1", "Permohonan SKU dikirim melalui formulir daring.", "2026-12-05T01:45:00Z"},
		{"sh-202", "app-002", domain.StatusDiajukan, domain.StatusTerverifikasi, "usr-admin-1", "Seluruh persyaratan simulasi dinyatakan lengkap.", "2026-12-05T06:10:00Z"},
		{"sh-203", "app-002", domain.StatusTerverifikasi, domain.StatusDiproses, "usr-admin-1", "Surat sedang disiapkan untuk penandatanganan.", "2026-12-06T02:00:00Z"},
		{"sh-204", "app-002", domain.StatusDiproses, domain.StatusSiapDiambil, "usr-admin-1", "Surat telah ditandatangani dan siap diambil pada jam kerja (Senin–Jumat, 08.00–14.00 WIB).", "2026-12-07T07:20:00Z"},

		{"sh-301", "app-003", "", domain.StatusDiajukan, "usr-warga-1", "Permohonan SKU dikirim melalui formulir daring.", "2026-12-06T06:15:00Z"},
		{"sh-302", "app-003", domain.StatusDiajukan, domain.StatusPerluPerbaikan, "usr-admin-1", "Mohon perjelas jenis usaha (misal: budidaya/pengepul hasil kebun) dan lengkapi keterangan wilayah RW pada lokasi usaha, lalu kirim ulang.", "2026-12-07T02:05:00Z"},

		{"sh-401", "app-004", "", domain.StatusDiajukan, "usr-warga-1", "Permohonan Surat Keterangan Domisili dikirim dan menunggu verifikasi.", "2026-12-08T03:12:00Z"},

		{"sh-501", "app-005", "", domain.StatusDiajukan, "usr-warga-2", "Permohonan SKTM dikirim melalui formulir daring.", "2026-12-06T03:00:00Z"},
		{"sh-502", "app-005", domain.StatusDiajukan, domain.StatusTerverifikasi, "usr-admin-1", "Dokumen simulasi dan pengantar RT/RW telah diperiksa.", "2026-12-07T03:30:00Z"},
		{"sh-503", "app-005", domain.StatusTerverifikasi, domain.StatusDiproses, "usr-admin-1", "Surat sedang disiapkan untuk penandatanganan Kepala Desa.", "2026-12-08T01:40:00Z"},

		{"sh-601", "app-006", "", domain.StatusDiajukan, "usr-warga-2", "Permohonan Surat Pengantar Nikah dikirim melalui formulir daring.", "2026-12-07T04:25:00Z"},
		{"sh-602", "app-006", domain.StatusDiajukan, domain.StatusTerverifikasi, "usr-admin-1", "Berkas pengantar lengkap dan siap masuk tahap pemrosesan.", "2026-12-08T02:15:00Z"},
	}

	for _, h := range history {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO status_history (id, application_id, previous_status, new_status, changed_by, note, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, h.id, h.appID, h.prev, h.next, h.changedBy, h.note, h.createdAt)
		if err != nil {
			return fmt.Errorf("gagal seed history %s: %w", h.id, err)
		}
	}

	return tx.Commit()
}

func defaultLetterTypes() []domain.LetterType {
	return []domain.LetterType{
		{
			ID:            "lt-sku",
			Code:          "SKU",
			Name:          "Surat Keterangan Usaha",
			Priority:      "P0",
			PriorityLabel: "P0 – Prioritas Utama",
			Description:   "Gunakan surat ini jika Anda menjalankan usaha di Desa Simpur dan perlu menerangkan kegiatan usaha tersebut untuk keperluan administrasi. Pada formulir, isi nama, jenis, dan lokasi usaha.",
			Usage:         "Administrasi usaha mikro/kecil, pengajuan dukungan permodalan/perbankan, atau kelengkapan dokumen kemitraan usaha.",
			Instructions:  "Lengkapi data usaha simulasi (nama, jenis, dan lokasi usaha) serta unggah dokumen identitas dan pendukung kependudukan simulasi (PDF/JPG/PNG, maks. 5 MB). Pengesahan surat fisik tetap dilakukan oleh Kepala Desa atau pihak yang mewakilinya.",
			Requirements: []string{
				"Dokumen identitas pemohon (simulasi)",
				"Dokumen pendukung kependudukan / pengantar RT-RW (simulasi)",
				"Informasi nama usaha",
				"Informasi jenis usaha",
				"Informasi lokasi usaha di Desa Simpur",
			},
			FormFields: []domain.FormFieldDef{
				{Key: "applicant_name", Label: "Nama pemohon", Type: "text", Required: true, Placeholder: "Contoh: Warga Simulasi 01"},
				{Key: "business_name", Label: "Nama usaha", Type: "text", Required: true, Placeholder: "Contoh: Warung Nanas Simulasi"},
				{Key: "business_type", Label: "Jenis usaha", Type: "text", Required: true, Placeholder: "Contoh: Pengolahan hasil kebun / sembako", FullWidth: true},
				{Key: "business_location", Label: "Lokasi usaha", Type: "textarea", Required: true, Placeholder: "Contoh: Wilayah RW 01, Desa Simpur, Kec. Belik (simulasi)", FullWidth: true},
			},
			AttachmentSlots: []domain.AttachmentSlotDef{
				{Key: "att_identitas", RequirementName: "Dokumen identitas simulasi", Required: true},
				{Key: "att_pendukung", RequirementName: "Dokumen pendukung kependudukan simulasi", Required: true},
			},
			IsActive:  true,
			SortOrder: 1,
		},
		{
			ID:            "lt-sktm",
			Code:          "SKTM",
			Name:          "Surat Keterangan Tidak Mampu",
			Priority:      "P1",
			PriorityLabel: "P1 – Layanan Tambahan",
			Description:   "Gunakan surat ini untuk menerangkan kondisi ekonomi keluarga saat mengurus bantuan atau layanan yang meminta SKTM. Pada formulir, isi jumlah tanggungan dan pilih kategori penghasilan bulanan.",
			Usage:         "Keperluan administrasi bantuan pendidikan, beasiswa, layanan kesehatan, atau program sosial sesuai ketentuan berlaku.",
			Instructions:  "Isi data simulasi kondisi keluarga, uraikan tujuan penggunaan surat dengan jelas, dan unggah dokumen contoh PDF/JPG/PNG (jangan mengunggah dokumen pribadi asli pada tahap uji).",
			Requirements: []string{
				"Dokumen identitas pemohon (simulasi)",
				"Dokumen pendukung kependudukan / KK (simulasi)",
				"Surat pengantar RT/RW (simulasi)",
				"Keterangan keperluan penggunaan surat",
			},
			FormFields: []domain.FormFieldDef{
				{Key: "applicant_name", Label: "Nama pemohon", Type: "text", Required: true, Placeholder: "Contoh: Warga Simulasi 02"},
				{Key: "wilayah", Label: "Wilayah RW", Type: "select", Required: true, Options: []string{"RW 01 (Simulasi)", "RW 02 (Simulasi)", "RW 03 / Dukuh Krikil (Simulasi)"}},
				{Key: "dependents", Label: "Jumlah tanggungan keluarga", Type: "number", Required: true, Placeholder: "Contoh: 3"},
				{Key: "income_bracket", Label: "Kategori penghasilan bulanan", Type: "select", Required: true, Options: []string{"Di bawah Rp1.000.000 (simulasi)", "Rp1.000.000 – Rp2.000.000 (simulasi)", "Lainnya / tidak tetap (simulasi)"}},
			},
			AttachmentSlots: []domain.AttachmentSlotDef{
				{Key: "att_identitas", RequirementName: "Dokumen identitas simulasi", Required: true},
				{Key: "att_pendukung", RequirementName: "Dokumen pendukung kependudukan simulasi", Required: true},
				{Key: "att_pengantar", RequirementName: "Surat pengantar RT/RW simulasi", Required: true},
			},
			IsActive:  true,
			SortOrder: 2,
		},
		{
			ID:            "lt-skd",
			Code:          "SKD",
			Name:          "Surat Keterangan Domisili",
			Priority:      "P1",
			PriorityLabel: "P1 – Layanan Tambahan",
			Description:   "Gunakan surat ini untuk menerangkan tempat tinggal Anda di Desa Simpur, baik menetap maupun sementara. Pada formulir, cantumkan wilayah RW dan lama tinggal.",
			Usage:         "Kelengkapan administrasi lamaran pekerjaan, pendaftaran sekolah, pembukaan rekening, atau keperluan lembaga lain.",
			Instructions:  "Lengkapi status tinggal dan keterangan wilayah RW simulasi (hindari menuliskan alamat rumah pribadi asli pada lingkungan uji).",
			Requirements: []string{
				"Dokumen identitas pemohon (simulasi)",
				"Surat pengantar RT/RW setempat (simulasi)",
				"Keterangan status dan lama tinggal di Desa Simpur",
			},
			FormFields: []domain.FormFieldDef{
				{Key: "applicant_name", Label: "Nama pemohon", Type: "text", Required: true, Placeholder: "Contoh: Warga Simulasi 01"},
				{Key: "residence_status", Label: "Status tinggal", Type: "select", Required: true, Options: []string{"Penduduk Tetap (Simulasi)", "Tinggal Sementara (Simulasi)"}},
				{Key: "duration_stay", Label: "Lama tinggal", Type: "text", Required: true, Placeholder: "Contoh: 5 tahun"},
				{Key: "wilayah", Label: "Wilayah RW", Type: "select", Required: true, Options: []string{"RW 01 (Simulasi)", "RW 02 (Simulasi)", "RW 03 / Dukuh Krikil (Simulasi)"}},
				{Key: "domicile_note", Label: "Keterangan alamat domisili", Type: "textarea", Required: true, Placeholder: "Contoh: Area RW 02, Desa Simpur, Kec. Belik (data simulasi)", FullWidth: true},
			},
			AttachmentSlots: []domain.AttachmentSlotDef{
				{Key: "att_identitas", RequirementName: "Dokumen identitas simulasi", Required: true},
				{Key: "att_pengantar", RequirementName: "Surat pengantar RT/RW simulasi", Required: true},
			},
			IsActive:  true,
			SortOrder: 3,
		},
		{
			ID:            "lt-spn",
			Code:          "SPN",
			Name:          "Surat Pengantar Nikah",
			Priority:      "P1",
			PriorityLabel: "P1 – Layanan Tambahan",
			Description:   "Gunakan surat ini untuk melengkapi berkas sebelum mendaftarkan pernikahan di KUA. Pada formulir, cantumkan nama calon pasangan, status perkawinan sebelumnya, dan KUA tujuan.",
			Usage:         "Persyaratan awal pengurusan pencatatan pernikahan di KUA Kecamatan Belik maupun instansi terkait.",
			Instructions:  "Masukkan nama simulasi pemohon dan calon pasangan, serta unggah berkas pengantar simulasi untuk diperiksa perangkat desa.",
			Requirements: []string{
				"Dokumen identitas calon mempelai (simulasi)",
				"Dokumen pendukung kependudukan / orang tua (simulasi)",
				"Surat pengantar RT/RW setempat (simulasi)",
				"Informasi rencana KUA tujuan",
			},
			FormFields: []domain.FormFieldDef{
				{Key: "applicant_name", Label: "Nama pemohon", Type: "text", Required: true, Placeholder: "Contoh: Warga Simulasi 02"},
				{Key: "partner_name", Label: "Nama calon pasangan", Type: "text", Required: true, Placeholder: "Contoh: Calon Pasangan Simulasi"},
				{Key: "marital_status", Label: "Status sebelumnya", Type: "select", Required: true, Options: []string{"Belum Menikah", "Cerai Hidup", "Cerai Mati"}},
				{Key: "kua_destination", Label: "KUA tujuan", Type: "text", Required: true, Placeholder: "Contoh: KUA Kecamatan Belik"},
			},
			AttachmentSlots: []domain.AttachmentSlotDef{
				{Key: "att_identitas", RequirementName: "Dokumen identitas calon mempelai simulasi", Required: true},
				{Key: "att_pendukung", RequirementName: "Dokumen pendukung kependudukan simulasi", Required: true},
				{Key: "att_pengantar", RequirementName: "Surat pengantar RT/RW simulasi", Required: true},
			},
			IsActive:  true,
			SortOrder: 4,
		},
	}
}

// buildSamplePDF menghasilkan berkas PDF 1.4 valid minimal (tanpa dependensi eksternal)
// sehingga lampiran seed data bisa benar-benar diunduh dan dibuka di browser/PDF viewer.
func buildSamplePDF(lines ...string) []byte {
	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 12 Tf\n50 760 Td\n18 TL\n")
	for i, line := range lines {
		esc := pdfEscapeASCII(line)
		if i == 0 {
			stream.WriteString(fmt.Sprintf("(%s) Tj\n", esc))
		} else {
			stream.WriteString(fmt.Sprintf("T* (%s) Tj\n", esc))
		}
	}
	stream.WriteString("ET\n")

	content := stream.String()
	objects := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(content), content),
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, obj := range objects {
		offsets[i] = pdf.Len()
		pdf.WriteString(obj)
	}
	xrefOffset := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objects)+1))
	for _, off := range offsets {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset))
	return pdf.Bytes()
}

func pdfEscapeASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r > 126 {
			b.WriteRune(' ')
			continue
		}
		switch r {
		case '\\', '(', ')':
			b.WriteRune('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
