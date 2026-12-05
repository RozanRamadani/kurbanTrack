package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type mockPoolLifecycle struct {
	pingErr     error
	pingCalled  int
	closeCalled int
}

func (m *mockPoolLifecycle) Ping(ctx context.Context) error {
	m.pingCalled++
	return m.pingErr
}

func (m *mockPoolLifecycle) Close() {
	m.closeCalled++
}

func TestConnectAndVerify_OpenPoolError(t *testing.T) {
	expectedErr := errors.New("parse error")
	pool := &mockPoolLifecycle{}

	got, err := connectAndVerify(context.Background(), "postgres://user:pass@localhost:5432/db", func(ctx context.Context, dsn string) (poolLifecycle, error) {
		return nil, expectedErr
	})

	if !errors.Is(err, expectedErr) {
		t.Fatalf("ekspektasi error %v, didapat: %v", expectedErr, err)
	}
	if got != nil {
		t.Errorf("ekspektasi pool nil saat openPool gagal, didapat: %v", got)
	}
	if pool.closeCalled != 0 {
		t.Errorf("ekspektasi Close tidak dipanggil saat openPool gagal, dipanggil %d kali", pool.closeCalled)
	}
}

func TestConnectAndVerify_NilPool(t *testing.T) {
	got, err := connectAndVerify(context.Background(), "postgres://user:pass@localhost:5432/db", func(ctx context.Context, dsn string) (poolLifecycle, error) {
		return nil, nil
	})

	if err == nil {
		t.Fatal("ekspektasi error ketika openPool mengembalikan pool nil, didapat nil")
	}
	if got != nil {
		t.Errorf("ekspektasi return pool nil, didapat: %v", got)
	}
}

func TestConnectAndVerify_PingFailure_ClosesPool(t *testing.T) {
	pingErr := context.DeadlineExceeded
	mockPool := &mockPoolLifecycle{pingErr: pingErr}

	got, err := connectAndVerify(context.Background(), "postgres://user:pass@localhost:5432/db", func(ctx context.Context, dsn string) (poolLifecycle, error) {
		return mockPool, nil
	})

	if err == nil {
		t.Fatal("ekspektasi error ketika Ping gagal, didapat nil")
	}
	if !errors.Is(err, pingErr) {
		t.Errorf("ekspektasi error mempertahankan cause %v, didapat: %v", pingErr, err)
	}
	if got != nil {
		t.Errorf("ekspektasi pool nil setelah Ping gagal, didapat: %v", got)
	}
	if mockPool.pingCalled != 1 {
		t.Errorf("ekspektasi Ping dipanggil 1 kali, dipanggil %d kali", mockPool.pingCalled)
	}
	if mockPool.closeCalled != 1 {
		t.Errorf("ekspektasi Close dipanggil 1 kali untuk cleanup saat Ping gagal, dipanggil %d kali", mockPool.closeCalled)
	}
}

func TestConnectAndVerify_PingFailure_RedactsCredentials(t *testing.T) {
	secret := "SuperSecretPassword123!"
	dsn := fmt.Sprintf("postgres://postgres:%s@localhost:5432/kurbantrack_db?sslmode=disable", secret)
	mockPool := &mockPoolLifecycle{
		pingErr: fmt.Errorf("dial tcp failed for dsn %s with password %s", dsn, secret),
	}

	got, err := connectAndVerify(context.Background(), dsn, func(ctx context.Context, dsn string) (poolLifecycle, error) {
		return mockPool, nil
	})

	if err == nil {
		t.Fatal("ekspektasi error saat Ping gagal, didapat nil")
	}
	if got != nil {
		t.Errorf("ekspektasi pool nil setelah Ping gagal, didapat: %v", got)
	}
	if mockPool.closeCalled != 1 {
		t.Errorf("ekspektasi Close dipanggil 1 kali saat Ping gagal, dipanggil %d kali", mockPool.closeCalled)
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error Ping tidak boleh membocorkan password database: %s", err.Error())
	}
	if strings.Contains(err.Error(), dsn) {
		t.Errorf("error Ping tidak boleh membocorkan DSN mentah: %s", err.Error())
	}
}

func TestConnectAndVerify_Success(t *testing.T) {
	mockPool := &mockPoolLifecycle{}

	got, err := connectAndVerify(context.Background(), "postgres://user:pass@localhost:5432/db", func(ctx context.Context, dsn string) (poolLifecycle, error) {
		return mockPool, nil
	})

	if err != nil {
		t.Fatalf("tidak seharusnya gagal saat openPool dan Ping sukses: %v", err)
	}
	if got != mockPool {
		t.Errorf("ekspektasi mengembalikan instance pool yang dibuat")
	}
	if mockPool.pingCalled != 1 {
		t.Errorf("ekspektasi Ping dipanggil 1 kali, dipanggil %d kali", mockPool.pingCalled)
	}
	if mockPool.closeCalled != 0 {
		t.Errorf("ekspektasi Close tidak dipanggil saat startup sukses, dipanggil %d kali", mockPool.closeCalled)
	}
}
