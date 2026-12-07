package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/app/service"
	"kurbantrack-backend/config"
	"kurbantrack-backend/database"
)

func main() {
	// 1. Inisialisasi logger
	appLogger := config.InitLogger()
	appLogger.Info.Println("Inisialisasi KurbanTrack Backend...")

	// 2. Memuat dan memvalidasi konfigurasi environment
	cfg := config.LoadConfig()
	if err := cfg.Validate(); err != nil {
		appLogger.Error.Fatalf("Inisialisasi aplikasi gagal: %v", err)
	}

	// 3. Menghubungkan dan memverifikasi koneksi pool PostgreSQL secara fail-fast
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	dbPool, err := database.ConnectPostgres(ctx, cfg.GetDSN())
	cancel()
	if err != nil {
		appLogger.Error.Fatalf(
			"Inisialisasi database PostgreSQL gagal (host=%s port=%s db=%s sslmode=%s): %v",
			cfg.DBHost, cfg.DBPort, cfg.DBName, cfg.DBSSLMode, err,
		)
	}
	defer dbPool.Close()
	appLogger.Info.Println("Koneksi ke PostgreSQL berhasil terhubung.")

	// 4. Inisialisasi repositories
	userRepo := repository.NewUserRepository(dbPool)
	animalRepo := repository.NewAnimalRepository(dbPool)
	distributionRepo := repository.NewDistributionRepository(dbPool)
	distributionLogRepo := repository.NewDistributionLogRepository(dbPool)

	// 5. Inisialisasi services
	healthService := service.NewHealthServiceWithLogger(dbPool, appLogger.Error)
	authService := service.NewAuthService(userRepo)
	animalService := service.NewAnimalService(animalRepo)
	distributionService := service.NewDistributionService(distributionRepo, animalRepo, distributionLogRepo)

	// 6. Inisialisasi aplikasi Fiber dengan dependency services
	app := config.NewApp(healthService, authService, animalService, distributionService)

	// 7. Menangani graceful shutdown dengan batas waktu 5 detik
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigChan
		appLogger.Info.Println("Menerima sinyal terminasi, mematikan server secara graceful (timeout 5 detik)...")
		if err := app.ShutdownWithTimeout(5 * time.Second); err != nil {
			appLogger.Error.Printf("Error saat shutdown server: %v", err)
		}
	}()

	// 8. Menjalankan server
	addr := fmt.Sprintf(":%s", cfg.AppPort)
	appLogger.Info.Printf("Server berjalan pada port %s", cfg.AppPort)
	if err := app.Listen(addr); err != nil {
		appLogger.Info.Printf("Server berhenti: %v", err)
	}
}
