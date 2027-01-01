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

	"github.com/joho/godotenv"

	"github.com/hezbims/kiossku-golang-be/internal/auth"
	"github.com/hezbims/kiossku-golang-be/internal/auth/register"
	authrepository "github.com/hezbims/kiossku-golang-be/internal/auth/shared/repository"
	"github.com/hezbims/kiossku-golang-be/internal/platform/config"
	"github.com/hezbims/kiossku-golang-be/internal/platform/database"
	"github.com/hezbims/kiossku-golang-be/internal/platform/httpserver"
	"github.com/hezbims/kiossku-golang-be/internal/platform/idempotency"
	"github.com/hezbims/kiossku-golang-be/internal/platform/middleware"
	"github.com/hezbims/kiossku-golang-be/internal/platform/supabase"
	"github.com/hezbims/kiossku-golang-be/internal/platform/worker"
	"github.com/hezbims/kiossku-golang-be/internal/platform/worker/jobs"
)

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("load .env: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	db, err := database.New(ctx, cfg.DatabaseURL)
	cancel()
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	authClient := supabase.NewAuthClient(cfg.SupabaseURL, cfg.SupabasePublishableKey, nil)
	authRepo := authrepository.NewRepository(db.Client, db.SQL)
	idempotencyRepo := idempotency.NewRepository(db.Client)
	registerService := register.NewService(authRepo, authClient)

	registerHandler := register.NewHandler(registerService)
	limiters := httpserver.RateLimiters{
		API:                middleware.NewLimiter(cfg.APIIPRateLimitPerMinute, time.Minute),
		RegisterIP:         middleware.NewLimiter(cfg.RegisterIPRateLimitPerMinute, time.Minute),
		RegisterIdentifier: middleware.NewLimiter(cfg.RegisterIdentifierRateLimitPerMinute, time.Minute),
	}

	workerRunner := worker.New(
		jobs.CleanupIdempotency(idempotencyRepo),
		jobs.CleanupRateLimiter(limiters.API, limiters.RegisterIP, limiters.RegisterIdentifier),
	)
	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		workerRunner.Run(workerCtx)
	}()

	router := httpserver.NewRouter(cfg, limiters)
	auth.RegisterRoutes(
		router.Group(cfg.APIBasePath),
		registerHandler,
		idempotencyRepo,
		limiters.RegisterIP,
		limiters.RegisterIdentifier,
	)
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("api listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve api: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown server: %v", err)
	}

	workerCancel()
	<-workerDone
}
