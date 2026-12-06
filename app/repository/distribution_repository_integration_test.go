package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kurbantrack-backend/app/model"

	"github.com/jackc/pgx/v5/pgxpool"
)

func validateSafeTestDatabaseName(t *testing.T, dbName string) {
	t.Helper()

	normalized := strings.ToLower(strings.TrimSpace(dbName))
	if normalized == "" || !strings.HasSuffix(normalized, "_test") {
		t.Fatalf(
			"FAIL-FAST: menolak operasi test destruktif pada database %q; nama database test wajib berakhiran '_test' (contoh: kurbantrack_test)",
			dbName,
		)
	}
}

func applyFreshTestMigrations(ctx context.Context, t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	var activeDB string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&activeDB); err != nil {
		t.Fatalf("FAIL-FAST: gagal memverifikasi database aktif sebelum reset schema: %v", err)
	}
	validateSafeTestDatabaseName(t, activeDB)

	// Reset schema public agar setiap eksekusi suite berada pada kondisi migration yang fresh & terisolasi
	if _, err := pool.Exec(ctx, `
		DROP SCHEMA IF EXISTS public CASCADE;
		CREATE SCHEMA public;
		GRANT ALL ON SCHEMA public TO CURRENT_USER;
	`); err != nil {
		t.Fatalf("gagal menyiapkan schema public yang bersih: %v", err)
	}

	migrationsDir := filepath.Join("..", "..", "migrations")
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		t.Fatalf("gagal membaca direktori migrations (%s): %v", migrationsDir, err)
	}

	var upFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".sql") && !strings.HasSuffix(name, ".down.sql") {
			upFiles = append(upFiles, name)
		}
	}
	sort.Strings(upFiles)

	if len(upFiles) == 0 {
		t.Fatalf("tidak ditemukan file migration .sql di %s", migrationsDir)
	}

	for _, fileName := range upFiles {
		fullPath := filepath.Join(migrationsDir, fileName)
		sqlBytes, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			t.Fatalf("gagal membaca file migration %s: %v", fullPath, readErr)
		}
		if _, execErr := pool.Exec(ctx, string(sqlBytes)); execErr != nil {
			t.Fatalf("gagal mengeksekusi migration %s: %v", fileName, execErr)
		}
	}

	// Validasi eksplisit bahwa seluruh tabel dan kolom kritikal sesuai dengan schema migration aktual
	requiredColumns := map[string][]string{
		"users":             {"id", "name", "email", "password_hash", "role", "region_rt"},
		"animals":           {"id", "code", "species", "weight_kg", "sohibul_name", "estimated_packages", "allocated_packages", "status"},
		"distributions":     {"id", "coupon_code", "animal_id", "coordinator_id", "recipient_nik", "recipient_name", "recipient_rt", "status", "redeemed_at"},
		"distribution_logs": {"id", "distribution_id", "actor_id", "from_status", "to_status", "note"},
	}

	for tableName, cols := range requiredColumns {
		for _, colName := range cols {
			var exists bool
			err := pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM information_schema.columns
					WHERE table_schema = 'public'
					  AND table_name = $1
					  AND column_name = $2
				)
			`, tableName, colName).Scan(&exists)
			if err != nil {
				t.Fatalf("gagal memvalidasi schema kolom %s.%s: %v", tableName, colName, err)
			}
			if !exists {
				t.Fatalf("FAIL-FAST: schema database test tidak lengkap, kolom %s.%s tidak ditemukan", tableName, colName)
			}
		}
	}
}

func setupTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("skipping PostgreSQL integration test: TEST_DATABASE_URL is not set")
	}

	if appDSN := strings.TrimSpace(os.Getenv("DATABASE_URL")); appDSN != "" && dsn == appDSN {
		t.Fatalf("FAIL-FAST: TEST_DATABASE_URL tidak boleh sama dengan DATABASE_URL aplikasi")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("gagal parsing TEST_DATABASE_URL: %v", err)
	}
	validateSafeTestDatabaseName(t, cfg.ConnConfig.Database)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("gagal membuat pool koneksi test DB: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("gagal ping test DB: %v", err)
	}

	var activeDB string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&activeDB); err != nil {
		pool.Close()
		t.Fatalf("gagal memverifikasi current_database(): %v", err)
	}
	validateSafeTestDatabaseName(t, activeDB)

	applyFreshTestMigrations(ctx, t, pool)

	cleanupTables(t, pool)
	t.Cleanup(func() {
		cleanupTables(t, pool)
		pool.Close()
	})

	return pool
}

func cleanupTables(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Fail-fast guard tepat sebelum TRUNCATE untuk mencegah penghapusan data non-test DB
	var activeDB string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&activeDB); err != nil {
		t.Fatalf("FAIL-FAST: gagal memverifikasi database aktif sebelum cleanup: %v", err)
	}
	validateSafeTestDatabaseName(t, activeDB)

	_, err := pool.Exec(ctx, `
		TRUNCATE TABLE distribution_logs, distributions, animals, users
		RESTART IDENTITY CASCADE
	`)
	if err != nil {
		t.Fatalf("gagal membersihkan tabel test: %v", err)
	}
}

func seedTestUser(t *testing.T, pool *pgxpool.Pool, email, role, regionRT string) int {
	t.Helper()
	ctx := context.Background()

	var userID int
	err := pool.QueryRow(ctx, `
		INSERT INTO users (name, email, password_hash, role, region_rt)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, "Tester "+role, email, "$2a$12$dummyhashedpasswordfortesting000000000000", role, regionRT).Scan(&userID)
	if err != nil {
		t.Fatalf("gagal seed user test: %v", err)
	}
	return userID
}

func seedTestAnimal(t *testing.T, pool *pgxpool.Pool, code, status string, estimatedPackages int) int {
	t.Helper()
	ctx := context.Background()

	var animalID int
	err := pool.QueryRow(ctx, `
		INSERT INTO animals (code, species, weight_kg, sohibul_name, estimated_packages, allocated_packages, status)
		VALUES ($1, 'sapi', 350.0, 'Hamba Allah', $2, 0, $3)
		RETURNING id
	`, code, estimatedPackages, status).Scan(&animalID)
	if err != nil {
		t.Fatalf("gagal seed animal test: %v", err)
	}
	return animalID
}

func TestDistributionRepository_Integration(t *testing.T) {
	pool := setupTestDB(t)
	repo := NewDistributionRepository(pool)
	ctx := context.Background()

	t.Run("AllocateCouponTx sukses menambah kuota dan mencatat audit log awal", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor1@kurbantrack.test", "koordinator_wilayah", "RT01")
		animalID := seedTestAnimal(t, pool, "SAPI-001", "slaughtered", 5)

		dist := &model.Distribution{
			CouponCode:    "KBN-2026-0001",
			AnimalID:      animalID,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900001",
			RecipientName: "Ahmad Fauzi",
			RecipientRT:   "RT01",
		}

		err := repo.AllocateCouponTx(ctx, dist, coordID, "Alokasi kupon tahap awal")
		if err != nil {
			t.Fatalf("expected nil error, got: %v", err)
		}
		if dist.ID == 0 {
			t.Fatalf("expected dist.ID > 0 after insert")
		}
		if dist.Status != model.DistributionStatusAllocated {
			t.Fatalf("expected status %q, got %q", model.DistributionStatusAllocated, dist.Status)
		}

		// Verifikasi counter allocated_packages bertambah 1
		var allocated int
		if err := pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalID).Scan(&allocated); err != nil {
			t.Fatalf("gagal query animals: %v", err)
		}
		if allocated != 1 {
			t.Fatalf("expected allocated_packages = 1, got %d", allocated)
		}

		// Verifikasi distribution_logs tercatat dengan from_status NULL -> allocated
		var logCount int
		var toStatus string
		var note string
		err = pool.QueryRow(ctx, `
			SELECT COUNT(*), MAX(to_status), COALESCE(MAX(note), '')
			FROM distribution_logs
			WHERE distribution_id = $1 AND actor_id = $2 AND from_status IS NULL
		`, dist.ID, coordID).Scan(&logCount, &toStatus, &note)
		if err != nil {
			t.Fatalf("gagal query distribution_logs: %v", err)
		}
		if logCount != 1 || toStatus != model.DistributionStatusAllocated || note != "Alokasi kupon tahap awal" {
			t.Fatalf("audit log tidak sesuai: count=%d, toStatus=%s, note=%s", logCount, toStatus, note)
		}
	})

	t.Run("AllocateCouponTx menolak hewan yang belum berstatus slaughtered", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor2@kurbantrack.test", "koordinator_wilayah", "RT02")
		animalID := seedTestAnimal(t, pool, "SAPI-002", "registered", 5)

		dist := &model.Distribution{
			CouponCode:    "KBN-2026-0002",
			AnimalID:      animalID,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900002",
			RecipientName: "Budi Santoso",
			RecipientRT:   "RT02",
		}

		err := repo.AllocateCouponTx(ctx, dist, coordID, "Percobaan alokasi sebelum disembelih")
		if !errors.Is(err, ErrAnimalNotSlaughtered) {
			t.Fatalf("expected ErrAnimalNotSlaughtered, got: %v", err)
		}

		var allocated int
		_ = pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalID).Scan(&allocated)
		if allocated != 0 {
			t.Fatalf("expected allocated_packages tetap 0, got %d", allocated)
		}
	})

	t.Run("AllocateCouponTx rollback kuota hewan saat NIK duplikat lintas hewan", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor3@kurbantrack.test", "koordinator_wilayah", "RT03")
		animalA := seedTestAnimal(t, pool, "SAPI-003A", "slaughtered", 5)
		animalB := seedTestAnimal(t, pool, "SAPI-003B", "slaughtered", 5)

		first := &model.Distribution{
			CouponCode:    "KBN-2026-0003",
			AnimalID:      animalA,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900003",
			RecipientName: "Siti Aminah",
			RecipientRT:   "RT03",
		}
		if err := repo.AllocateCouponTx(ctx, first, coordID, "Alokasi pertama"); err != nil {
			t.Fatalf("alokasi pertama gagal: %v", err)
		}

		duplicateNIK := &model.Distribution{
			CouponCode:    "KBN-2026-0004",
			AnimalID:      animalB,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900003", // NIK sama
			RecipientName: "Siti Aminah",
			RecipientRT:   "RT03",
		}
		err := repo.AllocateCouponTx(ctx, duplicateNIK, coordID, "Alokasi duplikat")
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected ErrConflict, got: %v", err)
		}

		var allocatedB int
		_ = pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalB).Scan(&allocatedB)
		if allocatedB != 0 {
			t.Fatalf("expected allocated_packages animalB rollback ke 0, got %d", allocatedB)
		}
	})

	t.Run("RedeemCouponTx mengubah status ke redeemed dan menolak double redeem", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor4@kurbantrack.test", "koordinator_wilayah", "RT04")
		panitiaID := seedTestUser(t, pool, "panitia4@kurbantrack.test", "panitia_distribusi", "RT04")
		animalID := seedTestAnimal(t, pool, "SAPI-004", "slaughtered", 5)

		dist := &model.Distribution{
			CouponCode:    "KBN-2026-0005",
			AnimalID:      animalID,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900005",
			RecipientName: "Hendra Wijaya",
			RecipientRT:   "RT04",
		}
		if err := repo.AllocateCouponTx(ctx, dist, coordID, "Alokasi"); err != nil {
			t.Fatalf("alokasi gagal: %v", err)
		}

		// Redeem lintas wilayah harus ditolak di dalam transaksi
		_, err := repo.RedeemCouponTx(ctx, dist.CouponCode, panitiaID, "RT99", "Percobaan redeem lintas wilayah")
		if !errors.Is(err, ErrForbiddenRegion) {
			t.Fatalf("expected ErrForbiddenRegion on cross-region redeem, got: %v", err)
		}

		redeemed, err := repo.RedeemCouponTx(ctx, dist.CouponCode, panitiaID, "RT04", "Paket daging diserahkan")
		if err != nil {
			t.Fatalf("redeem gagal: %v", err)
		}
		if redeemed.Status != model.DistributionStatusRedeemed || redeemed.RedeemedAt == nil {
			t.Fatalf("status redeem tidak valid: status=%s, redeemedAt=%v", redeemed.Status, redeemed.RedeemedAt)
		}

		// Percobaan redeem kedua harus ditolak
		_, err = repo.RedeemCouponTx(ctx, dist.CouponCode, panitiaID, "RT04", "Redeem ulang")
		if !errors.Is(err, ErrInvalidStatusTransition) {
			t.Fatalf("expected ErrInvalidStatusTransition on double redeem, got: %v", err)
		}

		// Pastikan terdapat 2 baris audit log (NULL->allocated dan allocated->redeemed)
		var totalLogs int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM distribution_logs WHERE distribution_id = $1`, dist.ID).Scan(&totalLogs)
		if totalLogs != 2 {
			t.Fatalf("expected 2 audit logs, got %d", totalLogs)
		}
	})

	t.Run("CancelCouponTx mengembalikan kuota paket dan memblokir redeem setelah dibatalkan", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor5@kurbantrack.test", "koordinator_wilayah", "RT05")
		animalID := seedTestAnimal(t, pool, "SAPI-005", "slaughtered", 2)

		dist := &model.Distribution{
			CouponCode:    "KBN-2026-0006",
			AnimalID:      animalID,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101900006",
			RecipientName: "Rina Marlina",
			RecipientRT:   "RT05",
		}
		if err := repo.AllocateCouponTx(ctx, dist, coordID, "Alokasi awal"); err != nil {
			t.Fatalf("alokasi gagal: %v", err)
		}

		// Cancel lintas wilayah harus ditolak di dalam transaksi
		_, err := repo.CancelCouponTx(ctx, dist.CouponCode, coordID, "RT99", "Percobaan cancel lintas wilayah")
		if !errors.Is(err, ErrForbiddenRegion) {
			t.Fatalf("expected ErrForbiddenRegion on cross-region cancel, got: %v", err)
		}

		cancelled, err := repo.CancelCouponTx(ctx, dist.CouponCode, coordID, "RT05", "Penerima pindah domisili")
		if err != nil {
			t.Fatalf("cancel gagal: %v", err)
		}
		if cancelled.Status != model.DistributionStatusCancelled {
			t.Fatalf("expected status cancelled, got %s", cancelled.Status)
		}

		// Kuota hewan harus kembali dari 1 menjadi 0
		var allocated int
		_ = pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalID).Scan(&allocated)
		if allocated != 0 {
			t.Fatalf("expected allocated_packages kembali ke 0, got %d", allocated)
		}

		// Kupon yang sudah dibatalkan tidak boleh bisa di-redeem
		_, err = repo.RedeemCouponTx(ctx, dist.CouponCode, coordID, "RT05", "Coba redeem kupon batal")
		if !errors.Is(err, ErrInvalidStatusTransition) {
			t.Fatalf("expected ErrInvalidStatusTransition, got: %v", err)
		}
	})
}

func TestDistributionRepository_Concurrency(t *testing.T) {
	pool := setupTestDB(t)
	repo := NewDistributionRepository(pool)
	ctx := context.Background()

	t.Run("Concurrent AllocateCouponTx mencegah over-allocation melebihi estimated_packages", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor-conc@kurbantrack.test", "koordinator_wilayah", "RT01")

		const maxQuota = 3
		const totalWorkers = 10
		animalID := seedTestAnimal(t, pool, "SAPI-CONC-01", "slaughtered", maxQuota)

		startCh := make(chan struct{})
		var wg sync.WaitGroup
		var successCount atomic.Int32
		var quotaExceededCount atomic.Int32
		var unexpectedErrCount atomic.Int32

		for i := 0; i < totalWorkers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-startCh

				dist := &model.Distribution{
					CouponCode:    fmt.Sprintf("KBN-CONC-%03d", idx),
					AnimalID:      animalID,
					CoordinatorID: coordID,
					RecipientNIK:  fmt.Sprintf("357801010191%04d", idx),
					RecipientName: fmt.Sprintf("Mustahik Concurrency %d", idx),
					RecipientRT:   "RT01",
				}

				err := repo.AllocateCouponTx(ctx, dist, coordID, "Concurrent allocation test")
				switch {
				case err == nil:
					successCount.Add(1)
				case errors.Is(err, ErrQuotaExceeded):
					quotaExceededCount.Add(1)
				default:
					unexpectedErrCount.Add(1)
					t.Errorf("worker %d mendapat error tak terduga: %v", idx, err)
				}
			}(i)
		}

		close(startCh)
		wg.Wait()

		if unexpectedErrCount.Load() != 0 {
			t.Fatalf("terdapat %d error tak terduga", unexpectedErrCount.Load())
		}
		if successCount.Load() != maxQuota {
			t.Fatalf("expected tepat %d alokasi berhasil, got %d", maxQuota, successCount.Load())
		}
		if quotaExceededCount.Load() != totalWorkers-maxQuota {
			t.Fatalf("expected %d gagal karena ErrQuotaExceeded, got %d", totalWorkers-maxQuota, quotaExceededCount.Load())
		}

		var allocated int
		_ = pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalID).Scan(&allocated)
		if allocated != maxQuota {
			t.Fatalf("expected allocated_packages = %d, got %d", maxQuota, allocated)
		}
	})

	t.Run("Concurrent RedeemCouponTx dan CancelCouponTx hanya mengizinkan satu pemenang", func(t *testing.T) {
		cleanupTables(t, pool)
		coordID := seedTestUser(t, pool, "koor-race@kurbantrack.test", "koordinator_wilayah", "RT01")
		panitiaID := seedTestUser(t, pool, "panitia-race@kurbantrack.test", "panitia_distribusi", "RT01")
		animalID := seedTestAnimal(t, pool, "SAPI-CONC-02", "slaughtered", 5)

		dist := &model.Distribution{
			CouponCode:    "KBN-RACE-001",
			AnimalID:      animalID,
			CoordinatorID: coordID,
			RecipientNIK:  "3578010101920001",
			RecipientName: "Mustahik Race Test",
			RecipientRT:   "RT01",
		}
		if err := repo.AllocateCouponTx(ctx, dist, coordID, "Alokasi awal race"); err != nil {
			t.Fatalf("alokasi awal gagal: %v", err)
		}

		startCh := make(chan struct{})
		var wg sync.WaitGroup
		var redeemWins atomic.Int32
		var cancelWins atomic.Int32
		var invalidTransitionCount atomic.Int32

		// 5 goroutine mencoba Redeem bersamaan
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				_, err := repo.RedeemCouponTx(ctx, dist.CouponCode, panitiaID, "RT01", "Concurrent redeem")
				switch {
				case err == nil:
					redeemWins.Add(1)
				case errors.Is(err, ErrInvalidStatusTransition):
					invalidTransitionCount.Add(1)
				default:
					t.Errorf("error tak terduga saat concurrent redeem: %v", err)
				}
			}()
		}

		// 5 goroutine mencoba Cancel bersamaan
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				_, err := repo.CancelCouponTx(ctx, dist.CouponCode, coordID, "RT01", "Concurrent cancel")
				switch {
				case err == nil:
					cancelWins.Add(1)
				case errors.Is(err, ErrInvalidStatusTransition):
					invalidTransitionCount.Add(1)
				default:
					t.Errorf("error tak terduga saat concurrent cancel: %v", err)
				}
			}()
		}

		close(startCh)
		wg.Wait()

		totalWins := redeemWins.Load() + cancelWins.Load()
		if totalWins != 1 {
			t.Fatalf("expected tepat 1 transaksi menang (redeem atau cancel), got %d (redeem=%d, cancel=%d)",
				totalWins, redeemWins.Load(), cancelWins.Load())
		}
		if invalidTransitionCount.Load() != 9 {
			t.Fatalf("expected 9 transaksi kalah dengan ErrInvalidStatusTransition, got %d", invalidTransitionCount.Load())
		}

		// Verifikasi konsistensi kuota hewan terhadap pemenang transaksi
		var allocated int
		_ = pool.QueryRow(ctx, `SELECT allocated_packages FROM animals WHERE id = $1`, animalID).Scan(&allocated)
		if redeemWins.Load() == 1 && allocated != 1 {
			t.Fatalf("redeem menang tetapi allocated_packages = %d (expected 1)", allocated)
		}
		if cancelWins.Load() == 1 && allocated != 0 {
			t.Fatalf("cancel menang tetapi allocated_packages = %d (expected 0)", allocated)
		}
	})
}
