package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config menyimpan konfigurasi runtime aplikasi dari environment variables (atau .env).
type Config struct {
	Addr           string
	DBPath         string
	UploadDir      string
	DemoMode       bool
	SecureCookie   bool
	SessionTTL     time.Duration
	MaxUploadBytes int64
	TrustedOrigin  string
}

// Load memuat konfigurasi dari file .env (jika ada, tanpa menimpa env OS) lalu membaca env vars.
func Load() Config {
	loadDotEnv(".env")

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	addr := strings.TrimSpace(os.Getenv("ADDR"))
	if addr == "" {
		addr = ":" + port
	}

	dbPath := strings.TrimSpace(os.Getenv("DB_PATH"))
	if dbPath == "" {
		dbPath = "data/simpur.db"
	}

	uploadDir := strings.TrimSpace(os.Getenv("UPLOAD_DIR"))
	if uploadDir == "" {
		uploadDir = "data/uploads"
	}

	demoMode := getBoolEnv("DEMO_MODE", true)
	secureCookie := getBoolEnv("SECURE_COOKIE", false)

	ttlHours := getIntEnv("SESSION_TTL_HOURS", 24)
	if ttlHours < 1 {
		ttlHours = 24
	}

	maxMB := getIntEnv("MAX_UPLOAD_MB", 5)
	if maxMB < 1 || maxMB > 25 {
		maxMB = 5
	}

	return Config{
		Addr:           addr,
		DBPath:         dbPath,
		UploadDir:      uploadDir,
		DemoMode:       demoMode,
		SecureCookie:   secureCookie,
		SessionTTL:     time.Duration(ttlHours) * time.Hour,
		MaxUploadBytes: int64(maxMB) * 1024 * 1024,
		TrustedOrigin:  strings.TrimRight(strings.TrimSpace(os.Getenv("TRUSTED_ORIGIN")), "/"),
	}
}

func getBoolEnv(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func getIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
