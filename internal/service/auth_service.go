package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"simpur-melayani/internal/domain"
	"simpur-melayani/internal/security"
	"simpur-melayani/internal/storage"
)

// AuthService mengelola registrasi warga, login Argon2id, dan sesi server-side.
type AuthService struct {
	repo       *storage.Repository
	sessionTTL time.Duration
	dummyHash  string
}

// NewAuthService membuat AuthService dengan dummy hash untuk mitigasi timing enumeration.
func NewAuthService(repo *storage.Repository, sessionTTL time.Duration) *AuthService {
	dummy, _ := security.HashPassword("DummyTimingGuardPassword123!")
	return &AuthService{
		repo:       repo,
		sessionTTL: sessionTTL,
		dummyHash:  dummy,
	}
}

// RegisterInput menampung data pendaftaran akun warga baru.
type RegisterInput struct {
	FullName        string
	Email           string
	Password        string
	PasswordConfirm string
	AreaNote        string
}

// AuthResult hasil login/registrasi yang berisi token sesi mentah (untuk cookie HttpOnly).
type AuthResult struct {
	RawToken string
	Session  domain.Session
	User     domain.User
}

// RegisterResident mendaftarkan akun warga baru (role selalu dikunci sebagai 'resident').
func (s *AuthService) RegisterResident(ctx context.Context, in RegisterInput) (*AuthResult, domain.FieldErrors, error) {
	errs := make(domain.FieldErrors)

	fullName := strings.TrimSpace(in.FullName)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	areaNote := strings.TrimSpace(in.AreaNote)

	if len(fullName) < 3 {
		errs["full_name"] = "Nama lengkap minimal 3 karakter."
	} else if len(fullName) > 100 {
		errs["full_name"] = "Nama lengkap maksimal 100 karakter."
	}

	if email == "" {
		errs["email"] = "Email wajib diisi."
	} else if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || !strings.Contains(email, ".") {
		errs["email"] = "Format email tidak valid (contoh: warga@contoh.id)."
	} else if len(email) > 120 {
		errs["email"] = "Email maksimal 120 karakter."
	}

	if len(in.Password) < 8 {
		errs["password"] = "Kata sandi minimal 8 karakter."
	} else if len(in.Password) > 128 {
		errs["password"] = "Kata sandi maksimal 128 karakter."
	}

	if in.PasswordConfirm != in.Password {
		errs["password_confirm"] = "Konfirmasi kata sandi tidak cocok."
	}

	if len(areaNote) > 120 {
		errs["area_note"] = "Keterangan wilayah maksimal 120 karakter."
	}

	if errs.HasAny() {
		return nil, errs, domain.ErrValidation
	}

	hash, err := security.HashPassword(in.Password)
	if err != nil {
		errs["password"] = err.Error()
		return nil, errs, domain.ErrValidation
	}

	uidHex, err := security.RandomHex(10)
	if err != nil {
		return nil, nil, err
	}

	user := domain.User{
		ID:           "usr-" + uidHex,
		Email:        email,
		FullName:     fullName,
		PasswordHash: hash,
		Role:         domain.RoleResident, // Dikunci server-side agar tidak bisa privilege escalation.
		AreaNote:     areaNote,
		IsDemo:       false,
		CreatedAt:    time.Now().UTC(),
	}

	if err := s.repo.CreateUser(ctx, user); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			errs["email"] = "Email tersebut sudah terdaftar. Silakan masuk."
			return nil, errs, domain.ErrConflict
		}
		return nil, nil, err
	}

	res, err := s.createSessionForUser(ctx, user)
	if err != nil {
		return nil, nil, err
	}
	return res, nil, nil
}

// Login memverifikasi email & password dengan Argon2id lalu membuat sesi server-side baru.
func (s *AuthService) Login(ctx context.Context, email, password string) (*AuthResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, fmt.Errorf("%w: email dan kata sandi wajib diisi", domain.ErrUnauthorized)
	}

	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Jalankan verifikasi dummy agar waktu respons seragam.
			if s.dummyHash != "" {
				_, _ = security.VerifyPassword(password, s.dummyHash)
			}
			return nil, fmt.Errorf("%w: email atau kata sandi salah", domain.ErrUnauthorized)
		}
		return nil, err
	}

	ok, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return nil, fmt.Errorf("%w: email atau kata sandi salah", domain.ErrUnauthorized)
	}

	return s.createSessionForUser(ctx, *user)
}

func (s *AuthService) createSessionForUser(ctx context.Context, user domain.User) (*AuthResult, error) {
	rawToken, err := security.RandomBase64URL(32)
	if err != nil {
		return nil, err
	}
	csrfToken, err := security.RandomBase64URL(32)
	if err != nil {
		return nil, err
	}
	sidHex, err := security.RandomHex(12)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	sess := domain.Session{
		ID:        "ses-" + sidHex,
		TokenHash: security.HashToken(rawToken),
		UserID:    user.ID,
		CSRFToken: csrfToken,
		ExpiresAt: now.Add(s.sessionTTL),
		CreatedAt: now,
	}

	if err := s.repo.CreateSession(ctx, sess); err != nil {
		return nil, err
	}

	return &AuthResult{
		RawToken: rawToken,
		Session:  sess,
		User:     user,
	}, nil
}

// Authenticate memeriksa cookie sesi mentah terhadap SQLite dan memvalidasi masa berlaku.
func (s *AuthService) Authenticate(ctx context.Context, rawToken string) (*domain.Session, *domain.User, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, nil, domain.ErrUnauthorized
	}
	hash := security.HashToken(rawToken)
	sess, user, err := s.repo.GetSessionByTokenHash(ctx, hash)
	if err != nil {
		return nil, nil, domain.ErrUnauthorized
	}
	if time.Now().UTC().After(sess.ExpiresAt) {
		_ = s.repo.DeleteSessionByTokenHash(ctx, hash)
		return nil, nil, domain.ErrUnauthorized
	}
	return sess, user, nil
}

// Logout menghapus sesi dari database.
func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	return s.repo.DeleteSessionByTokenHash(ctx, security.HashToken(rawToken))
}

// PurgeExpiredSessions membersihkan sesi kedaluwarsa.
func (s *AuthService) PurgeExpiredSessions(ctx context.Context) error {
	return s.repo.DeleteExpiredSessions(ctx, time.Now().UTC())
}
