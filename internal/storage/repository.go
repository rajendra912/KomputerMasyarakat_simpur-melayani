package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
)

// Repository membungkus seluruh query SQL terparameter pada SQLite.
type Repository struct {
	db *sql.DB
}

// NewRepository membuat instance repository baru.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// DB mengembalikan handle *sql.DB untuk healthcheck atau reset demo.
func (r *Repository) DB() *sql.DB {
	return r.db
}

// Ping memeriksa kesehatan koneksi database.
func (r *Repository) Ping(ctx context.Context) error {
	return r.db.PingContext(ctx)
}

/* ========================= USERS & SESSIONS ========================= */

func (r *Repository) CreateUser(ctx context.Context, u domain.User) error {
	isDemo := 0
	if u.IsDemo {
		isDemo = 1
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO users (id, email, full_name, password_hash, role, area_note, is_demo, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, u.ID, strings.ToLower(strings.TrimSpace(u.Email)), u.FullName, u.PasswordHash, u.Role, u.AreaNote, isDemo, u.CreatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.ErrConflict
		}
		return err
	}
	return nil
}

func (r *Repository) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, email, full_name, password_hash, role, area_note, is_demo, created_at
		FROM users WHERE lower(email) = lower(?)
	`, strings.TrimSpace(email))
	return scanUser(row)
}

func (r *Repository) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, email, full_name, password_hash, role, area_note, is_demo, created_at
		FROM users WHERE id = ?
	`, id)
	return scanUser(row)
}

func scanUser(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var isDemo int
	var createdStr string
	if err := row.Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.Role, &u.AreaNote, &isDemo, &createdStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	u.IsDemo = isDemo == 1
	u.CreatedAt = parseTime(createdStr)
	return &u, nil
}

func (r *Repository) CreateSession(ctx context.Context, s domain.Session) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO sessions (id, token_hash, user_id, csrf_token, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, s.ID, s.TokenHash, s.UserID, s.CSRFToken, s.ExpiresAt.UTC().Format(time.RFC3339), s.CreatedAt.UTC().Format(time.RFC3339))
	return err
}

func (r *Repository) GetSessionByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, *domain.User, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT
			s.id, s.token_hash, s.user_id, s.csrf_token, s.expires_at, s.created_at,
			u.id, u.email, u.full_name, u.password_hash, u.role, u.area_note, u.is_demo, u.created_at
		FROM sessions s
		INNER JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?
	`, tokenHash)

	var s domain.Session
	var u domain.User
	var sExp, sCreated, uCreated string
	var isDemo int
	err := row.Scan(
		&s.ID, &s.TokenHash, &s.UserID, &s.CSRFToken, &sExp, &sCreated,
		&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.Role, &u.AreaNote, &isDemo, &uCreated,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, domain.ErrNotFound
		}
		return nil, nil, err
	}
	s.ExpiresAt = parseTime(sExp)
	s.CreatedAt = parseTime(sCreated)
	u.IsDemo = isDemo == 1
	u.CreatedAt = parseTime(uCreated)
	return &s, &u, nil
}

func (r *Repository) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (r *Repository) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.UTC().Format(time.RFC3339))
	return err
}

/* ========================= LETTER TYPES ========================= */

func (r *Repository) ListLetterTypes(ctx context.Context, activeOnly bool) ([]domain.LetterType, error) {
	query := `
		SELECT id, code, name, priority, priority_label, description, usage_text, instructions,
		       requirements_json, form_fields_json, attachment_slots_json, is_active, sort_order, updated_at
		FROM letter_types
	`
	if activeOnly {
		query += ` WHERE is_active = 1`
	}
	query += ` ORDER BY sort_order ASC, code ASC`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.LetterType
	for rows.Next() {
		lt, err := scanLetterType(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, lt)
	}
	return out, rows.Err()
}

func (r *Repository) GetLetterTypeByID(ctx context.Context, id string) (*domain.LetterType, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, code, name, priority, priority_label, description, usage_text, instructions,
		       requirements_json, form_fields_json, attachment_slots_json, is_active, sort_order, updated_at
		FROM letter_types WHERE id = ?
	`, id)
	lt, err := scanLetterType(row)
	if err != nil {
		return nil, err
	}
	return &lt, nil
}

func (r *Repository) GetLetterTypeByCode(ctx context.Context, code string) (*domain.LetterType, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, code, name, priority, priority_label, description, usage_text, instructions,
		       requirements_json, form_fields_json, attachment_slots_json, is_active, sort_order, updated_at
		FROM letter_types WHERE lower(code) = lower(?)
	`, strings.TrimSpace(code))
	lt, err := scanLetterType(row)
	if err != nil {
		return nil, err
	}
	return &lt, nil
}

func (r *Repository) UpdateLetterType(ctx context.Context, id, description, usage, instructions string, requirements []string, isActive bool, updatedAt time.Time) error {
	reqJSON, err := json.Marshal(requirements)
	if err != nil {
		return err
	}
	activeInt := 0
	if isActive {
		activeInt = 1
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE letter_types
		SET description = ?, usage_text = ?, instructions = ?, requirements_json = ?, is_active = ?, updated_at = ?
		WHERE id = ?
	`, description, usage, instructions, string(reqJSON), activeInt, updatedAt.UTC().Format(time.RFC3339), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLetterType(sc rowScanner) (domain.LetterType, error) {
	var lt domain.LetterType
	var reqJSON, ffJSON, attJSON, updatedStr string
	var activeInt int
	if err := sc.Scan(
		&lt.ID, &lt.Code, &lt.Name, &lt.Priority, &lt.PriorityLabel,
		&lt.Description, &lt.Usage, &lt.Instructions,
		&reqJSON, &ffJSON, &attJSON, &activeInt, &lt.SortOrder, &updatedStr,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return lt, domain.ErrNotFound
		}
		return lt, err
	}
	_ = json.Unmarshal([]byte(reqJSON), &lt.Requirements)
	_ = json.Unmarshal([]byte(ffJSON), &lt.FormFields)
	_ = json.Unmarshal([]byte(attJSON), &lt.AttachmentSlots)
	lt.IsActive = activeInt == 1
	lt.UpdatedAt = parseTime(updatedStr)
	return lt, nil
}

/* ========================= APPLICATIONS ========================= */

// CreateApplicationTx menyimpan pengajuan baru, nomor unik (BR-01), lampiran, dan status_history secara atomik.
func (r *Repository) CreateApplicationTx(ctx context.Context, app *domain.Application, attachments []domain.Attachment, initialNote string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	year := app.SubmittedAt.In(wibLocation()).Year()
	seqKey := fmt.Sprintf("SM-%d", year)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_sequences (seq_key, last_value) VALUES (?, 0)
		ON CONFLICT(seq_key) DO NOTHING
	`, seqKey); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE app_sequences SET last_value = last_value + 1 WHERE seq_key = ?`, seqKey); err != nil {
		return err
	}
	var seqVal int
	if err := tx.QueryRowContext(ctx, `SELECT last_value FROM app_sequences WHERE seq_key = ?`, seqKey).Scan(&seqVal); err != nil {
		return err
	}

	app.ApplicationNumber = fmt.Sprintf("%s-%03d", seqKey, seqVal)
	app.Status = domain.StatusDiajukan // BR-03

	fdJSON, err := json.Marshal(app.FormData)
	if err != nil {
		return err
	}
	submittedStr := app.SubmittedAt.UTC().Format(time.RFC3339)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO applications (
			id, application_number, user_id, letter_type_id, form_data_json, applicant_name,
			purpose, status, correction_note, submitted_at, updated_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, NULL)
	`, app.ID, app.ApplicationNumber, app.UserID, app.LetterTypeID, string(fdJSON),
		app.ApplicantName, app.Purpose, app.Status, submittedStr, submittedStr); err != nil {
		return err
	}

	for _, att := range attachments {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (
				id, application_id, slot_key, requirement_name, file_name, stored_name,
				file_type, file_size, verified, uploaded_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
		`, att.ID, app.ID, att.SlotKey, att.RequirementName, att.FileName, att.StoredName,
			att.FileType, att.FileSize, att.UploadedAt.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}

	histID, err := newID("sh")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO status_history (id, application_id, previous_status, new_status, changed_by, note, created_at)
		VALUES (?, ?, '', ?, ?, ?, ?)
	`, histID, app.ID, domain.StatusDiajukan, app.UserID, initialNote, submittedStr); err != nil {
		return err
	}

	return tx.Commit()
}

// ResubmitApplicationTx memperbarui pengajuan berstatus Perlu Perbaikan dengan nomor tetap sama (BR-07).
// Mengembalikan daftar stored_name file lama yang digantikan agar bisa dihapus dari disk setelah commit.
func (r *Repository) ResubmitApplicationTx(
	ctx context.Context,
	appID, ownerUserID string,
	formData map[string]string,
	applicantName, purpose, revisionNote string,
	replacedAttachments []domain.Attachment,
	now time.Time,
) ([]string, *domain.Application, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var curUserID, curStatus, appNum string
	err = tx.QueryRowContext(ctx, `SELECT user_id, status, application_number FROM applications WHERE id = ?`, appID).
		Scan(&curUserID, &curStatus, &appNum)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, domain.ErrNotFound
		}
		return nil, nil, err
	}
	if curUserID != ownerUserID {
		return nil, nil, domain.ErrForbidden
	}
	if err := domain.ValidateTransition(curStatus, domain.StatusDiajukan, domain.RoleResident, "", false); err != nil {
		return nil, nil, err
	}

	fdJSON, err := json.Marshal(formData)
	if err != nil {
		return nil, nil, err
	}
	nowStr := now.UTC().Format(time.RFC3339)

	// Reset status verifikasi dokumen saat warga mengirim ulang agar diperiksa ulang perangkat desa.
	if _, err := tx.ExecContext(ctx, `UPDATE attachments SET verified = 0 WHERE application_id = ?`, appID); err != nil {
		return nil, nil, err
	}

	var obsoleteStored []string
	for _, att := range replacedAttachments {
		rows, err := tx.QueryContext(ctx, `SELECT stored_name FROM attachments WHERE application_id = ? AND slot_key = ?`, appID, att.SlotKey)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var oldName string
			if scanErr := rows.Scan(&oldName); scanErr == nil && oldName != "" {
				obsoleteStored = append(obsoleteStored, oldName)
			}
		}
		_ = rows.Close()

		if _, err := tx.ExecContext(ctx, `DELETE FROM attachments WHERE application_id = ? AND slot_key = ?`, appID, att.SlotKey); err != nil {
			return nil, nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (
				id, application_id, slot_key, requirement_name, file_name, stored_name,
				file_type, file_size, verified, uploaded_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
		`, att.ID, appID, att.SlotKey, att.RequirementName, att.FileName, att.StoredName,
			att.FileType, att.FileSize, att.UploadedAt.UTC().Format(time.RFC3339)); err != nil {
			return nil, nil, err
		}
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE applications
		SET form_data_json = ?, applicant_name = ?, purpose = ?, status = ?, updated_at = ?
		WHERE id = ?
	`, string(fdJSON), applicantName, purpose, domain.StatusDiajukan, nowStr, appID); err != nil {
		return nil, nil, err
	}

	histNote := "Pemohon memperbaiki data/dokumen dan mengirim ulang permohonan dengan nomor yang sama."
	if strings.TrimSpace(revisionNote) != "" {
		histNote = "Pengajuan diperbaiki & dikirim ulang: " + strings.TrimSpace(revisionNote)
	}
	histID, err := newID("sh")
	if err != nil {
		return nil, nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO status_history (id, application_id, previous_status, new_status, changed_by, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, histID, appID, curStatus, domain.StatusDiajukan, ownerUserID, histNote, nowStr); err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	updated, err := r.GetApplicationByID(ctx, appID)
	if err != nil {
		return obsoleteStored, &domain.Application{ID: appID, ApplicationNumber: appNum, Status: domain.StatusDiajukan}, nil
	}
	return obsoleteStored, updated, nil
}

// TransitionStatusTx melakukan perubahan status secara atomik dan mencatat audit trail (FR-40).
func (r *Repository) TransitionStatusTx(
	ctx context.Context,
	appID, actorID, actorRole, targetStatus, note string,
	signedConfirmed bool,
	now time.Time,
) (*domain.Application, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var curStatus, curCorr string
	if err := tx.QueryRowContext(ctx, `SELECT status, correction_note FROM applications WHERE id = ?`, appID).
		Scan(&curStatus, &curCorr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}

	if err := domain.ValidateTransition(curStatus, targetStatus, actorRole, note, signedConfirmed); err != nil {
		return nil, err
	}

	trimmedNote := strings.TrimSpace(note)
	nextCorr := curCorr
	switch targetStatus {
	case domain.StatusPerluPerbaikan:
		nextCorr = trimmedNote
	case domain.StatusTerverifikasi:
		nextCorr = ""
	}

	nowStr := now.UTC().Format(time.RFC3339)
	if targetStatus == domain.StatusSelesai {
		_, err = tx.ExecContext(ctx, `
			UPDATE applications
			SET status = ?, correction_note = ?, updated_at = ?, completed_at = ?
			WHERE id = ?
		`, targetStatus, nextCorr, nowStr, nowStr, appID)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE applications
			SET status = ?, correction_note = ?, updated_at = ?
			WHERE id = ?
		`, targetStatus, nextCorr, nowStr, appID)
	}
	if err != nil {
		return nil, err
	}

	histNote := trimmedNote
	if histNote == "" {
		histNote = domain.DefaultTransitionNote(targetStatus)
	}
	histID, err := newID("sh")
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO status_history (id, application_id, previous_status, new_status, changed_by, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, histID, appID, curStatus, targetStatus, actorID, histNote, nowStr); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetApplicationByID(ctx, appID)
}

func (r *Repository) GetApplicationByID(ctx context.Context, id string) (*domain.Application, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT
			a.id, a.application_number, a.user_id, a.letter_type_id, a.form_data_json,
			a.applicant_name, a.purpose, a.status, a.correction_note,
			a.submitted_at, a.updated_at, a.completed_at,
			lt.code, lt.name, u.full_name, u.email
		FROM applications a
		INNER JOIN letter_types lt ON lt.id = a.letter_type_id
		INNER JOIN users u ON u.id = a.user_id
		WHERE a.id = ?
	`, id)
	app, err := scanApplication(row)
	if err != nil {
		return nil, err
	}
	return &app, nil
}

// GetPublicTicketStatus hanya mengambil metadata non-pribadi sesuai prinsip minimisasi data UU PDP.
func (r *Repository) GetPublicTicketStatus(ctx context.Context, appNumber string) (*domain.PublicTicketStatus, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT a.application_number, lt.code, lt.name, a.status, a.submitted_at, a.updated_at, a.completed_at
		FROM applications a
		INNER JOIN letter_types lt ON lt.id = a.letter_type_id
		WHERE upper(a.application_number) = upper(?)
	`, strings.TrimSpace(appNumber))

	var dto domain.PublicTicketStatus
	var subStr, updStr string
	var compStr sql.NullString
	if err := row.Scan(&dto.ApplicationNumber, &dto.LetterCode, &dto.LetterName, &dto.Status, &subStr, &updStr, &compStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	dto.StatusDescription = domain.StatusDescription(dto.Status)
	dto.SubmittedAt = parseTime(subStr)
	dto.UpdatedAt = parseTime(updStr)
	if compStr.Valid && compStr.String != "" {
		t := parseTime(compStr.String)
		dto.CompletedAt = &t
	}
	return &dto, nil
}

func (r *Repository) ListApplications(ctx context.Context, f domain.ApplicationFilter) ([]domain.Application, error) {
	var conds []string
	var args []any

	if f.UserID != "" {
		conds = append(conds, "a.user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Status != "" && f.Status != "ALL" {
		conds = append(conds, "a.status = ?")
		args = append(args, f.Status)
	}
	if f.LetterTypeID != "" && f.LetterTypeID != "ALL" {
		conds = append(conds, "a.letter_type_id = ?")
		args = append(args, f.LetterTypeID)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		escaped := escapeLike(strings.ToLower(q))
		pattern := "%" + escaped + "%"
		conds = append(conds, `(
			lower(a.application_number) LIKE ? ESCAPE '\'
			OR lower(a.applicant_name) LIKE ? ESCAPE '\'
			OR lower(u.full_name) LIKE ? ESCAPE '\'
			OR lower(lt.code) LIKE ? ESCAPE '\'
			OR lower(lt.name) LIKE ? ESCAPE '\'
		)`)
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}

	query := `
		SELECT
			a.id, a.application_number, a.user_id, a.letter_type_id, a.form_data_json,
			a.applicant_name, a.purpose, a.status, a.correction_note,
			a.submitted_at, a.updated_at, a.completed_at,
			lt.code, lt.name, u.full_name, u.email
		FROM applications a
		INNER JOIN letter_types lt ON lt.id = a.letter_type_id
		INNER JOIN users u ON u.id = a.user_id
	`
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY a.updated_at DESC, a.submitted_at DESC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Application
	for rows.Next() {
		app, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, app)
	}
	return out, rows.Err()
}

func (r *Repository) GetStats(ctx context.Context, userID string) (domain.ApplicationStats, error) {
	var stats domain.ApplicationStats
	var rows *sql.Rows
	var err error
	if userID != "" {
		rows, err = r.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM applications WHERE user_id = ? GROUP BY status`, userID)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM applications GROUP BY status`)
	}
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			return stats, err
		}
		stats.Total += cnt
		switch st {
		case domain.StatusDiajukan:
			stats.Diajukan = cnt
		case domain.StatusPerluPerbaikan:
			stats.PerluPerbaikan = cnt
		case domain.StatusTerverifikasi:
			stats.Terverifikasi = cnt
		case domain.StatusDiproses:
			stats.Diproses = cnt
		case domain.StatusSiapDiambil:
			stats.SiapDiambil = cnt
		case domain.StatusSelesai:
			stats.Selesai = cnt
		}
	}
	return stats, rows.Err()
}

func scanApplication(sc rowScanner) (domain.Application, error) {
	var a domain.Application
	var fdJSON, subStr, updStr string
	var compStr sql.NullString
	err := sc.Scan(
		&a.ID, &a.ApplicationNumber, &a.UserID, &a.LetterTypeID, &fdJSON,
		&a.ApplicantName, &a.Purpose, &a.Status, &a.CorrectionNote,
		&subStr, &updStr, &compStr,
		&a.LetterCode, &a.LetterName, &a.OwnerName, &a.OwnerEmail,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return a, domain.ErrNotFound
		}
		return a, err
	}
	a.FormData = make(map[string]string)
	_ = json.Unmarshal([]byte(fdJSON), &a.FormData)
	a.SubmittedAt = parseTime(subStr)
	a.UpdatedAt = parseTime(updStr)
	if compStr.Valid && compStr.String != "" {
		t := parseTime(compStr.String)
		a.CompletedAt = &t
	}
	return a, nil
}

/* ========================= ATTACHMENTS & HISTORY ========================= */

func (r *Repository) ListAttachmentsByAppID(ctx context.Context, appID string) ([]domain.Attachment, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, application_id, slot_key, requirement_name, file_name, stored_name,
		       file_type, file_size, verified, uploaded_at
		FROM attachments
		WHERE application_id = ?
		ORDER BY rowid ASC
	`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Attachment
	for rows.Next() {
		att, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, att)
	}
	return out, rows.Err()
}

func (r *Repository) GetAttachmentByID(ctx context.Context, id string) (*domain.Attachment, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, application_id, slot_key, requirement_name, file_name, stored_name,
		       file_type, file_size, verified, uploaded_at
		FROM attachments WHERE id = ?
	`, id)
	att, err := scanAttachment(row)
	if err != nil {
		return nil, err
	}
	return &att, nil
}

func (r *Repository) SetAttachmentVerified(ctx context.Context, attID string, verified bool) (*domain.Attachment, error) {
	att, err := r.GetAttachmentByID(ctx, attID)
	if err != nil {
		return nil, err
	}
	var status string
	if err := r.db.QueryRowContext(ctx, `SELECT status FROM applications WHERE id = ?`, att.ApplicationID).Scan(&status); err != nil {
		return nil, err
	}
	if status == domain.StatusSelesai {
		return nil, fmt.Errorf("%w: pengajuan Selesai tidak dapat diubah (BR-11)", domain.ErrInvalidTransition)
	}
	v := 0
	if verified {
		v = 1
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE attachments SET verified = ? WHERE id = ?`, v, attID); err != nil {
		return nil, err
	}
	att.Verified = verified
	return att, nil
}

func scanAttachment(sc rowScanner) (domain.Attachment, error) {
	var a domain.Attachment
	var v int
	var upStr string
	if err := sc.Scan(
		&a.ID, &a.ApplicationID, &a.SlotKey, &a.RequirementName, &a.FileName,
		&a.StoredName, &a.FileType, &a.FileSize, &v, &upStr,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return a, domain.ErrNotFound
		}
		return a, err
	}
	a.Verified = v == 1
	a.UploadedAt = parseTime(upStr)
	return a, nil
}

func (r *Repository) ListStatusHistoryByAppID(ctx context.Context, appID string) ([]domain.StatusHistory, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT h.id, h.application_id, h.previous_status, h.new_status,
		       h.changed_by, u.full_name, u.role, h.note, h.created_at
		FROM status_history h
		INNER JOIN users u ON u.id = h.changed_by
		WHERE h.application_id = ?
		ORDER BY h.created_at DESC, h.rowid DESC
	`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.StatusHistory
	for rows.Next() {
		var h domain.StatusHistory
		var createdStr string
		if err := rows.Scan(
			&h.ID, &h.ApplicationID, &h.PreviousStatus, &h.NewStatus,
			&h.ChangedBy, &h.ChangedByName, &h.ChangedByRole, &h.Note, &createdStr,
		); err != nil {
			return nil, err
		}
		h.CreatedAt = parseTime(createdStr)
		out = append(out, h)
	}
	return out, rows.Err()
}

/* ========================= HELPERS ========================= */

func parseTime(raw string) time.Time {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	return time.Time{}
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func newID(prefix string) (string, error) {
	h, err := security.RandomHex(10)
	if err != nil {
		return "", err
	}
	return prefix + "-" + h, nil
}

func wibLocation() *time.Location {
	return time.FixedZone("WIB", 7*3600)
}
