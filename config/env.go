package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	AppPort    string
	AppEnv     string
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string
	JWTSecret  string
}

func LoadConfig() *Config {
	// Memuat file .env jika ada di environment lokal (termasuk saat dieksekusi dari subdirektori test)
	_ = godotenv.Load(".env")
	_ = godotenv.Load("../.env")

	return &Config{
		AppPort:    getEnv("APP_PORT", "8080"),
		AppEnv:     getEnv("APP_ENV", "development"),
		DBHost:     getEnv("DB_HOST", "localhost"),
		DBPort:     getEnv("DB_PORT", "5432"),
		DBUser:     getEnv("DB_USER", "postgres"),
		DBPassword: getEnv("DB_PASSWORD", "postgres"),
		DBName:     getEnv("DB_NAME", "kurbantrack_db"),
		DBSSLMode:  getEnv("DB_SSLMODE", "disable"),
		JWTSecret:  os.Getenv("JWT_SECRET"),
	}
}

// MinProductionJWTSecretLength adalah panjang minimum JWT_SECRET (dalam byte) untuk environment production.
const MinProductionJWTSecretLength = 32

func isPlaceholderJWTSecret(secret string) bool {
	switch strings.ToLower(strings.TrimSpace(secret)) {
	case "your_jwt_secret_key_here",
		"replace_with_a_long_random_secret",
		"changeme",
		"secret",
		"jwt_secret":
		return true
	default:
		return false
	}
}

// Validate memastikan parameter konfigurasi esensial terisi, kuat, dan tidak memakai placeholder di production.
func (c *Config) Validate() error {
	secret := strings.TrimSpace(c.JWTSecret)
	if secret == "" {
		return errors.New("JWT_SECRET wajib dikonfigurasi dan tidak boleh kosong")
	}

	if strings.EqualFold(strings.TrimSpace(c.AppEnv), "production") {
		if isPlaceholderJWTSecret(secret) {
			return errors.New("JWT_SECRET tidak boleh menggunakan nilai placeholder pada environment production")
		}
		if len(secret) < MinProductionJWTSecretLength {
			return fmt.Errorf("JWT_SECRET minimal %d karakter/byte pada environment production", MinProductionJWTSecretLength)
		}
	}

	return nil
}

func (c *Config) GetDSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		c.DBUser,
		c.DBPassword,
		c.DBHost,
		c.DBPort,
		c.DBName,
		c.DBSSLMode,
	)
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists && value != "" {
		return value
	}
	return defaultValue
}
