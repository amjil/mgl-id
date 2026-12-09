package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/amjil/mgl-id/internal/mail"
)

// Config holds process configuration loaded from the environment.
type Config struct {
	HTTPAddr               string
	Issuer                 string
	DatabaseURL            string
	SecureCookie           bool
	Env                    string
	HMACSecret             []byte
	DeletionGraceDays      int
	JWKSOverlapSecs        int
	RegistrationReviewMode string // conditional | always | never
	SMTP                   mail.SMTPConfig
}

// Load reads configuration from environment variables.
func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:               getenv("HTTP_ADDR", ":4004"),
		Issuer:                 strings.TrimRight(getenv("MGL_ID_ISSUER", "http://100.64.0.8:4004"), "/"),
		DatabaseURL:            os.Getenv("DATABASE_URL"),
		SecureCookie:           getenvBool("SECURE_COOKIE", false),
		Env:                    getenv("APP_ENV", "development"),
		DeletionGraceDays:      getenvInt("DELETION_GRACE_DAYS", 14),
		JWKSOverlapSecs:        getenvInt("JWKS_OVERLAP_SECONDS", 3600),
		RegistrationReviewMode: strings.ToLower(getenv("REGISTRATION_REVIEW_MODE", "conditional")),
		SMTP: mail.SMTPConfig{
			Host:     os.Getenv("SMTP_HOST"),
			Port:     getenvInt("SMTP_PORT", 587),
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     getenv("SMTP_FROM", "noreply@id.amjil.net"),
			TLSMode:  getenv("SMTP_TLS", "starttls"),
		},
	}

	if cfg.Issuer == "" {
		return Config{}, fmt.Errorf("MGL_ID_ISSUER is required")
	}

	secret := os.Getenv("FOSITE_GLOBAL_SECRET")
	if secret == "" {
		// Ephemeral secret for local/dev; set FOSITE_GLOBAL_SECRET in production.
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return Config{}, err
		}
		secret = hex.EncodeToString(b)
	}
	if len(secret) < 32 {
		return Config{}, fmt.Errorf("FOSITE_GLOBAL_SECRET must be at least 32 characters")
	}
	cfg.HMACSecret = []byte(secret)

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
