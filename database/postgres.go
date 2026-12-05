package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type poolLifecycle interface {
	Ping(ctx context.Context) error
	Close()
}

var (
	dsnCredPattern   = regexp.MustCompile(`(postgres(?:ql)?://)([^@\s]+)@`)
	libpqPassPattern = regexp.MustCompile(`(?:^|\s)password\s*=\s*(?:'([^']*)'|"([^"]*)"|([^\s]+))`)
)

func extractDSNSecrets(dsn string) []string {
	var secrets []string
	seen := make(map[string]struct{})
	addSecret := func(s string) {
		if s == "" {
			return
		}
		if _, exists := seen[s]; !exists {
			seen[s] = struct{}{}
			secrets = append(secrets, s)
		}
	}

	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok {
			addSecret(pw)
		}
	}

	// Fallback untuk URL DSN yang tidak valid sehingga gagal diparse oleh url.Parse
	if schemeIdx := strings.Index(dsn, "://"); schemeIdx != -1 {
		rest := dsn[schemeIdx+3:]
		if atIdx := strings.Index(rest, "@"); atIdx != -1 {
			userInfo := rest[:atIdx]
			if colonIdx := strings.Index(userInfo, ":"); colonIdx != -1 {
				rawPw := userInfo[colonIdx+1:]
				addSecret(rawPw)
				if decoded, err := url.QueryUnescape(rawPw); err == nil {
					addSecret(decoded)
				}
			}
		}
	}

	// Fallback untuk format DSN libpq key=value (misal password=rahasia)
	for _, match := range libpqPassPattern.FindAllStringSubmatch(dsn, -1) {
		for i := 1; i < len(match); i++ {
			addSecret(match[i])
		}
	}

	return secrets
}

func sanitizePostgresError(err error, dsn string) string {
	if err == nil {
		return ""
	}

	msg := err.Error()
	if dsn != "" {
		msg = strings.ReplaceAll(msg, dsn, "[REDACTED_DSN]")
	}

	for _, secret := range extractDSNSecrets(dsn) {
		msg = strings.ReplaceAll(msg, secret, "[REDACTED]")
	}

	msg = dsnCredPattern.ReplaceAllString(msg, "${1}[REDACTED]@")
	return msg
}

// NewPostgresPool membuat dan mengonfigurasi connection pool PostgreSQL tanpa mengeksekusi Ping.
func NewPostgresPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("gagal mem-parsing DSN PostgreSQL: %s", sanitizePostgresError(err, dsn))
	}

	// Konfigurasi pool koneksi
	poolConfig.MaxConns = 25
	poolConfig.MinConns = 5
	poolConfig.MaxConnLifetime = 1 * time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		sanitized := sanitizePostgresError(err, dsn)
		if sanitized == err.Error() {
			return nil, fmt.Errorf("gagal membuat connection pool PostgreSQL: %w", err)
		}
		return nil, fmt.Errorf("gagal membuat connection pool PostgreSQL: %s", sanitized)
	}

	return pool, nil
}

func connectAndVerify(
	ctx context.Context,
	dsn string,
	openPool func(context.Context, string) (poolLifecycle, error),
) (poolLifecycle, error) {
	pool, err := openPool(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if pool == nil {
		return nil, errors.New("gagal membuat connection pool PostgreSQL: pool bernilai nil")
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		sanitized := sanitizePostgresError(err, dsn)
		if sanitized == err.Error() {
			return nil, fmt.Errorf("gagal melakukan ping ke PostgreSQL: %w", err)
		}
		return nil, fmt.Errorf("gagal melakukan ping ke PostgreSQL: %s", sanitized)
	}

	return pool, nil
}

// ConnectPostgres membuat connection pool PostgreSQL dan memverifikasi koneksi melalui Ping.
// Jika Ping gagal, pool ditutup secara eksplisit sebelum mengembalikan error.
func ConnectPostgres(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	var createdPool *pgxpool.Pool
	_, err := connectAndVerify(ctx, dsn, func(ctx context.Context, dsn string) (poolLifecycle, error) {
		pool, err := NewPostgresPool(ctx, dsn)
		if err != nil {
			return nil, err
		}
		if pool == nil {
			return nil, nil
		}
		createdPool = pool
		return pool, nil
	})
	if err != nil {
		return nil, err
	}

	return createdPool, nil
}
