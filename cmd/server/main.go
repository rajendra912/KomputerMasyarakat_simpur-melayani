package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"simpur-melayani/internal/config"
	"simpur-melayani/internal/service"
	"simpur-melayani/internal/storage"
	"simpur-melayani/internal/web"
)

func main() {
	cfg := config.Load()

	db, err := storage.OpenSQLite(cfg.DBPath)
	if err != nil {
		log.Fatalf("gagal inisialisasi SQLite: %v", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf("peringatan saat menutup database: %v", closeErr)
		}
	}()

	ctx := context.Background()
	if err := storage.EnsureSeed(ctx, db, cfg.UploadDir); err != nil {
		log.Fatalf("gagal mengisi seed data awal: %v", err)
	}

	repo := storage.NewRepository(db)
	authSvc := service.NewAuthService(repo, cfg.SessionTTL)
	appSvc := service.NewAppService(repo, cfg.UploadDir, cfg.MaxUploadBytes, cfg.DemoMode)

	// Bersihkan sesi kedaluwarsa saat startup dan secara berkala setiap 1 jam.
	_ = authSvc.PurgeExpiredSessions(ctx)
	stopCleanup := make(chan struct{})
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_ = authSvc.PurgeExpiredSessions(context.Background())
			case <-stopCleanup:
				return
			}
		}
	}()

	webSrv, err := web.NewServer(cfg, authSvc, appSvc)
	if err != nil {
		log.Fatalf("gagal inisialisasi server web: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           webSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("Simpur Melayani aktif di http://localhost%s (db=%s, uploads=%s, demo_mode=%t)",
			displayAddr(cfg.Addr), cfg.DBPath, cfg.UploadDir, cfg.DemoMode)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("server berhenti dengan error: %v", err)
	case sig := <-sigCh:
		log.Printf("menerima sinyal %s, menghentikan server dengan rapi...", sig)
	}

	close(stopCleanup)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("error graceful shutdown: %v", err)
	}
	log.Println("server berhenti.")
}

func displayAddr(addr string) string {
	if len(addr) > 0 && addr[0] == ':' {
		return addr
	}
	return " (" + addr + ")"
}
