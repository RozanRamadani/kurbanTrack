package config_test

import (
	"strings"
	"testing"

	"kurbantrack-backend/config"
)

func TestConfig_Validate_MissingJWTSecret(t *testing.T) {
	cfg := &config.Config{
		JWTSecret: "",
	}

	if err := cfg.Validate(); err == nil {
		t.Error("seharusnya menghasilkan error saat JWTSecret kosong")
	}

	cfgWhitespace := &config.Config{
		JWTSecret: "   ",
	}

	if err := cfgWhitespace.Validate(); err == nil {
		t.Error("seharusnya menghasilkan error saat JWTSecret hanya berupa whitespace")
	}
}

func TestConfig_Validate_ValidJWTSecret(t *testing.T) {
	cfg := &config.Config{
		JWTSecret: "super-secret-jwt-key",
	}

	if err := cfg.Validate(); err != nil {
		t.Errorf("tidak seharusnya error saat JWTSecret terisi: %v", err)
	}
}

func TestConfig_Validate_Production_RejectsPlaceholderSecret(t *testing.T) {
	placeholders := []string{
		"your_jwt_secret_key_here",
		"YOUR_JWT_SECRET_KEY_HERE",
		"replace_with_a_long_random_secret",
		"changeme",
		"secret",
		"jwt_secret",
	}

	for _, envName := range []string{"production", "PRODUCTION"} {
		for _, secret := range placeholders {
			cfg := &config.Config{
				AppEnv:    envName,
				JWTSecret: secret,
			}
			err := cfg.Validate()
			if err == nil {
				t.Errorf("production seharusnya menolak placeholder secret %q", secret)
				continue
			}
			lowerSecret := strings.ToLower(secret)
			if lowerSecret != "secret" && lowerSecret != "jwt_secret" && strings.Contains(strings.ToLower(err.Error()), lowerSecret) {
				t.Errorf("error Validate() tidak boleh membocorkan nilai secret (%q): %v", secret, err)
			}
		}
	}
}

func TestConfig_Validate_Production_RejectsShortSecret(t *testing.T) {
	shortSecrets := []string{
		"short-key",
		strings.Repeat("k", config.MinProductionJWTSecretLength-1),
	}

	for _, secret := range shortSecrets {
		cfg := &config.Config{
			AppEnv:    "production",
			JWTSecret: secret,
		}
		err := cfg.Validate()
		if err == nil {
			t.Errorf("production seharusnya menolak secret dengan panjang %d byte", len(secret))
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error Validate() tidak boleh membocorkan nilai secret: %v", err)
		}
	}
}

func TestConfig_Validate_Production_AcceptsStrongSecret(t *testing.T) {
	strongSecrets := []string{
		strings.Repeat("x", config.MinProductionJWTSecretLength),
		"kurbantrack-prod-signing-key-2026-random-48bytes",
	}

	for _, secret := range strongSecrets {
		cfg := &config.Config{
			AppEnv:    "production",
			JWTSecret: secret,
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("production seharusnya menerima secret kuat (%d byte), didapat error: %v", len(secret), err)
		}
	}
}

func TestConfig_Validate_Development_AllowsShorterNonEmptySecret(t *testing.T) {
	cfg := &config.Config{
		AppEnv:    "development",
		JWTSecret: "dev-short-key",
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("development seharusnya tetap mengizinkan secret lokal non-kosong: %v", err)
	}
}
