// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package config

import (
	"fmt"
	"net/mail"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"

	"github.com/rekanara/nara-clipper/be/internal/platform/crypto"
)

type Config struct {
	Env                        string
	Port                       int
	WebURL                     string
	CORSOrigins                []string
	DatabaseURL                string
	RedisURL                   string
	JWTSecret                  string
	RefreshPepper              string
	SMTPHost                   string
	SMTPPort                   int
	SMTPUsername               string
	SMTPPassword               string
	SMTPFrom                   string
	ThrottleLimit              int
	LoginThrottleLimit         int
	LogLevel                   string
	SuperAdminEmail            string
	SuperAdminPassword         string
	TrustProxy                 bool
	MinioEndpoint              string
	MinioAccessKey             string
	MinioSecretKey             string
	MinioBucket                string
	MinioUseSSL                bool
	MinioPublicEndpoint        string
	StoragePublicURL           string
	FirebaseServiceAccountPath string
	MidtransServerKey          string
	MidtransProduction         bool
	WebhookThrottleLimit       int
	SentryDSN                  string
	SentryEnvironment          string

	// Nara Clipper.
	EncryptionKeys       string // APP_ENCRYPTION_KEYS, see crypto.ParseKeyring
	BackupDir            string // BACKUP_DIR: migrate backs up here first; empty = no automatic backup
	GoogleClientID       string
	GoogleClientSecret   string
	GoogleIssuer         string
	GoogleRedirectURL    string
	GoogleAllowedDomains []string
	StorageQuotaBytes    int64
}

// GoogleEnabled: "Sign in with Google" is optional (PRD 6.5).
func (c Config) GoogleEnabled() bool { return c.GoogleClientID != "" && c.GoogleClientSecret != "" }

// exampleEncryptionKey is the .env.example key (base64 of "change-me-change-me-change-me-32").
const exampleEncryptionKey = "Y2hhbmdlLW1lLWNoYW5nZS1tZS1jaGFuZ2UtbWUtMzI="

func (c Config) Production() bool { return c.Env == "production" }

// Load reads .env (if present) then the environment. Fails fast on bad config.
func Load() (Config, error) {
	_ = godotenv.Load()
	var errs []string
	str := func(key, def string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		return def
	}
	num := func(key string, def int) int {
		v := str(key, "")
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, key+" must be a number")
		}
		return n
	}
	required := func(key string) string {
		v := str(key, "")
		if v == "" {
			errs = append(errs, key+" is required")
		}
		return v
	}

	c := Config{
		Env:                        str("APP_ENV", "development"),
		Port:                       num("APP_PORT", 3000),
		WebURL:                     strings.TrimRight(str("WEB_URL", "http://localhost:5173"), "/"),
		DatabaseURL:                required("DATABASE_URL"),
		RedisURL:                   str("REDIS_URL", ""),
		JWTSecret:                  required("JWT_ACCESS_SECRET"),
		RefreshPepper:              required("REFRESH_TOKEN_PEPPER"),
		SMTPHost:                   str("SMTP_HOST", ""),
		SMTPPort:                   num("SMTP_PORT", 1025),
		SMTPUsername:               str("SMTP_USERNAME", ""),
		SMTPPassword:               str("SMTP_PASSWORD", ""),
		SMTPFrom:                   str("SMTP_FROM", "noreply@app.local"),
		ThrottleLimit:              num("THROTTLE_LIMIT", 100),
		LoginThrottleLimit:         num("LOGIN_THROTTLE_LIMIT", 10),
		LogLevel:                   str("LOG_LEVEL", "info"),
		SuperAdminEmail:            strings.ToLower(str("SUPER_ADMIN_EMAIL", "")),
		SuperAdminPassword:         str("SUPER_ADMIN_PASSWORD", ""),
		TrustProxy:                 str("TRUST_PROXY", "false") == "true",
		MinioEndpoint:              str("MINIO_ENDPOINT", ""),
		MinioAccessKey:             str("MINIO_ACCESS_KEY", ""),
		MinioSecretKey:             str("MINIO_SECRET_KEY", ""),
		MinioBucket:                str("MINIO_BUCKET", "app"),
		MinioUseSSL:                str("MINIO_USE_SSL", "false") == "true",
		MinioPublicEndpoint:        strings.TrimRight(str("MINIO_PUBLIC_ENDPOINT", ""), "/"),
		StoragePublicURL:           strings.TrimRight(str("STORAGE_PUBLIC_URL", ""), "/"),
		FirebaseServiceAccountPath: str("FIREBASE_SERVICE_ACCOUNT_PATH", ""),
		MidtransServerKey:          str("MIDTRANS_SERVER_KEY", ""),
		MidtransProduction:         str("MIDTRANS_IS_PRODUCTION", "false") == "true",
		WebhookThrottleLimit:       num("WEBHOOK_THROTTLE_LIMIT", 300),
		SentryDSN:                  str("SENTRY_DSN", ""),
		SentryEnvironment:          str("SENTRY_ENVIRONMENT", ""),
		EncryptionKeys:             required("APP_ENCRYPTION_KEYS"),
		BackupDir:                  str("BACKUP_DIR", ""),
		GoogleClientID:             str("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:         str("GOOGLE_CLIENT_SECRET", ""),
		GoogleIssuer:               strings.TrimRight(str("GOOGLE_ISSUER", "https://accounts.google.com"), "/"),
		GoogleRedirectURL:          str("GOOGLE_REDIRECT_URL", ""),
		StorageQuotaBytes:          int64(num("STORAGE_QUOTA_GB", 0)) << 30,
	}
	if c.GoogleRedirectURL == "" {
		c.GoogleRedirectURL = c.WebURL + "/api/v1/auth/google/callback"
	}
	for _, d := range strings.Split(str("GOOGLE_ALLOWED_DOMAINS", ""), ",") {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			c.GoogleAllowedDomains = append(c.GoogleAllowedDomains, d)
		}
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		errs = append(errs, "GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET must be set together")
	}
	if c.EncryptionKeys != "" {
		if _, err := crypto.ParseKeyring(c.EncryptionKeys); err != nil {
			errs = append(errs, err.Error())
		}
	}
	for _, o := range strings.Split(str("CORS_ORIGIN", ""), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}
	if len(c.JWTSecret) > 0 && len(c.JWTSecret) < 32 {
		errs = append(errs, "JWT_ACCESS_SECRET must be at least 32 chars")
	}
	if len(c.RefreshPepper) > 0 && len(c.RefreshPepper) < 16 {
		errs = append(errs, "REFRESH_TOKEN_PEPPER must be at least 16 chars")
	}
	// The repo is public, so the placeholders in .env.example are known to
	// everyone: a production boot with them would let anyone forge tokens.
	if c.Production() {
		for key, v := range map[string]string{"JWT_ACCESS_SECRET": c.JWTSecret, "REFRESH_TOKEN_PEPPER": c.RefreshPepper} {
			if strings.Contains(strings.ToLower(v), "change-me") {
				errs = append(errs, key+" still has the .env.example placeholder")
			}
		}
	}
	if c.Production() && strings.Contains(c.EncryptionKeys, exampleEncryptionKey) {
		errs = append(errs, "APP_ENCRYPTION_KEYS still has the .env.example placeholder")
	}
	if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
		errs = append(errs, "SMTP_FROM must be an email")
	}
	if len(errs) > 0 {
		return c, fmt.Errorf("invalid config: %s", strings.Join(errs, "; "))
	}
	return c, nil
}
