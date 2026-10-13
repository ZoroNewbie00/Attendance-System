// Package main is the entry point for the AttendSync backend server.
// It initializes all dependencies, starts the gRPC server with middleware,
// runs background workers, and runs an HTTP health check server alongside.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/attendsync/backend/internal/analytics"
	"github.com/attendsync/backend/internal/auth"
	"github.com/attendsync/backend/internal/config"
	"github.com/attendsync/backend/internal/database"
	"github.com/attendsync/backend/internal/exporter"
	"github.com/attendsync/backend/internal/gamification"
	"github.com/attendsync/backend/internal/hardening"
	"github.com/attendsync/backend/internal/httpapi"
	"github.com/attendsync/backend/internal/ics"
	"github.com/attendsync/backend/internal/leave"
	"github.com/attendsync/backend/internal/middleware"
	"github.com/attendsync/backend/internal/notification"
	"github.com/attendsync/backend/internal/push"
	"github.com/attendsync/backend/internal/redisclient"
	"github.com/attendsync/backend/internal/repository"
	"github.com/attendsync/backend/internal/riskengine"
	"github.com/attendsync/backend/internal/service/attendance"
	"github.com/attendsync/backend/internal/service/authsvc"
	"github.com/attendsync/backend/internal/session"
	"github.com/attendsync/backend/internal/sso"
	"github.com/attendsync/backend/internal/storage"
	"github.com/attendsync/backend/internal/validation"
	webauthnpkg "github.com/attendsync/backend/internal/webauthn"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	// ── Load Configuration ──────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	// ── Setup Structured Logger ─────────────────────────────────────
	logLevel := slog.LevelInfo
	if cfg.Env == "development" {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: true,
	}))
	slog.SetDefault(logger)

	slog.Info("starting AttendSync backend",
		"env", cfg.Env,
		"grpc_port", cfg.GRPCPort,
		"http_port", cfg.HTTPPort,
	)

	// ── Initialize Database ─────────────────────────────────────────
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	slog.Info("connected to PostgreSQL")

	// ── Initialize Redis ────────────────────────────────────────────
	rdb, err := redisclient.Connect(ctx, cfg.RedisURL)
	if err != nil {
		slog.Error("failed to connect to Redis", "error", err)
		os.Exit(1)
	}
	defer rdb.Close()
	slog.Info("connected to Redis")

	// ── Initialize Repositories ─────────────────────────────────────
	userRepo := repository.NewUserRepo(db)
	sessionRepo := repository.NewSessionRepo(db)
	enrollRepo := repository.NewEnrollmentRepo(db)
	scheduleRepo := repository.NewScheduleRepo(db)

	// ── Initialize Session Manager ──────────────────────────────────
	sessMgr := session.NewManager(rdb)

	// ── Initialize Validation Pipeline ──────────────────────────────
	validationCfg := &validation.Config{
		GPSAccuracyThreshold:    30.0,
		VelocityThresholdKmh:    15.0,
		MaxAttemptsPerSession:   3,
		MockLocationStrikeLimit: 2,
		MockLocationWindowDays:  30,
		IPIntelAPIKey:           cfg.IPIntelAPIKey,
		IPIntelProvider:         cfg.IPIntelProvider,
	}
	pipeline := validation.NewPipeline(sessMgr, rdb, validationCfg)

	// ── Initialize Services ─────────────────────────────────────────
	attendanceSvc := attendance.NewService(
		cfg, sessionRepo, userRepo, enrollRepo, scheduleRepo,
		sessMgr, pipeline, rdb,
	)

	authSvc := authsvc.NewService(cfg, userRepo, sessMgr, rdb)

	notifSvc := notification.NewService(
		rdb, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, cfg.VAPIDSubject,
	)

	analyticsSvc := analytics.NewService(db)
	leaveSvc := leave.NewService(db)

	storageSvc, err := storage.NewClient(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket)
	if err != nil {
		slog.Warn("object storage not configured — leave document upload disabled", "error", err)
	} else if err := storageSvc.EnsureBucket(context.Background()); err != nil {
		slog.Warn("object storage bucket unavailable — leave document upload disabled", "error", err)
		storageSvc = nil
	}

	// ── New Feature Services ────────────────────────────────────────
	gamificationSvc := gamification.NewService(db, rdb)
	riskEngineSvc := riskengine.NewService(db, rdb)
	exporterSvc := exporter.NewService(db)

	webauthnSvc := webauthnpkg.NewService(
		db, rdb,
		cfg.WebAuthnRPID, cfg.WebAuthnRPName, cfg.WebAuthnOrigin,
	)

	var ssoSvc *sso.Service
	if cfg.MicrosoftClientID != "" || cfg.GoogleClientID != "" {
		var ssoConfigs []*sso.Config
		if cfg.MicrosoftClientID != "" {
			ssoConfigs = append(ssoConfigs, &sso.Config{
				Provider:       sso.ProviderMicrosoft,
				ClientID:       cfg.MicrosoftClientID,
				ClientSecret:   cfg.MicrosoftClientSecret,
				TenantID:       cfg.MicrosoftTenantID,
				RedirectURI:    cfg.MicrosoftRedirectURI,
				AllowedDomains: cfg.SSOAllowedDomains,
			})
		}
		if cfg.GoogleClientID != "" {
			ssoConfigs = append(ssoConfigs, &sso.Config{
				Provider:       sso.ProviderGoogle,
				ClientID:       cfg.GoogleClientID,
				ClientSecret:   cfg.GoogleClientSecret,
				RedirectURI:    cfg.GoogleRedirectURI,
				AllowedDomains: cfg.SSOAllowedDomains,
			})
		}
		ssoSvc = sso.NewService(ssoConfigs...)
		slog.Info("SSO configured", "providers", len(ssoConfigs))
	} else {
		slog.Info("SSO not configured — skipping (set MICROSOFT_CLIENT_ID or GOOGLE_CLIENT_ID to enable)")
	}

	// JWT manager for HTTP auth middleware
	jwtManager := auth.NewJWTManager(cfg.JWTPublicKey, cfg.JWTPrivateKey, cfg.JWTAccessTTL)

	// Push notification dispatcher
	pushDispatcher := push.NewDispatcher(notifSvc, analyticsSvc, rdb)
	_ = pushDispatcher // used in background workers below

	// ── Create gRPC Server ──────────────────────────────────────────
	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			middleware.LoggingInterceptor(),
			middleware.RecoveryInterceptor(),
			middleware.AuthInterceptor(cfg),
		),
		grpc.ChainStreamInterceptor(
			middleware.StreamLoggingInterceptor(),
			middleware.StreamRecoveryInterceptor(),
			middleware.StreamAuthInterceptor(cfg),
		),
	)

	// TODO: Register generated gRPC service servers once proto generation is run
	// attendancev1.RegisterAttendanceServiceServer(grpcServer, attendanceSvc)
	// authv1.RegisterAuthServiceServer(grpcServer, authSvc)
	// adminv1.RegisterAdminServiceServer(grpcServer, adminSvc)

	// Enable reflection for development tooling (grpcurl, grpcui)
	if cfg.Env == "development" {
		reflection.Register(grpcServer)
		slog.Info("gRPC reflection enabled (development mode)")
	}

	// ── Start Background Workers ────────────────────────────────────
	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()

	streamHub := attendance.NewStreamHub()

	// Session expiry worker — polls for and finalizes expired sessions
	go attendanceSvc.StartExpiryWorker(workerCtx)

	// Re-verification worker [EDGE-5] — sends re-verification pulses
	go attendanceSvc.StartReverifyWorker(workerCtx)

	// Redis Pub/Sub listener — bridges events to gRPC stream clients
	go attendanceSvc.StartPubSubListener(workerCtx, streamHub)

	// Push notification workers
	go pushDispatcher.StartShortageWarningWorker(workerCtx)
	go pushDispatcher.ListenForSessionEvents(workerCtx)

	// Dropout risk prediction worker — sweeps attendance patterns every 6h
	go riskEngineSvc.StartWorker(workerCtx)

	// ICS auto-open worker — opens sessions automatically based on imported timetables
	icsScheduleAdapter := icsScheduleRepoAdapter{repo: scheduleRepo}
	go ics.StartAutoOpenWorker(workerCtx, icsScheduleAdapter, func(ctx context.Context, scheduleID, professorID string) error {
		// TODO: wire to attendanceSvc.StartSessionFromSchedule once that method exists
		slog.Info("auto-open: would start session", "schedule_id", scheduleID, "professor_id", professorID)
		return nil
	}, cfg.RiskEngineLeadMinutes)

	slog.Info("background workers started",
		"workers", []string{
			"expiry_worker", "reverify_worker", "pubsub_listener",
			"shortage_warning", "push_event_listener",
			"risk_engine", "ics_auto_open",
		},
	)

	// ── Start gRPC Server ───────────────────────────────────────────
	grpcLis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.GRPCPort))
	if err != nil {
		slog.Error("failed to listen for gRPC", "port", cfg.GRPCPort, "error", err)
		os.Exit(1)
	}

	go func() {
		slog.Info("gRPC server listening", "port", cfg.GRPCPort)
		if err := grpcServer.Serve(grpcLis); err != nil {
			slog.Error("gRPC server failed", "error", err)
			os.Exit(1)
		}
	}()

	// ── Start HTTP Server (REST API + Health + Metrics) ─────────────
	httpMux := http.NewServeMux()

	// Mount REST API routes
	apiRouter := httpapi.NewRouter(authSvc, attendanceSvc, analyticsSvc, leaveSvc, jwtManager, streamHub, storageSvc)
	apiRouter.Mount(httpMux)
	apiRouter.MountFeatureRoutes(httpMux, webauthnSvc, gamificationSvc, riskEngineSvc, ssoSvc, exporterSvc)

	// Health checks
	httpMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		checkCtx, checkCancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer checkCancel()

		if err := db.Ping(checkCtx); err != nil {
			http.Error(w, "database unhealthy", http.StatusServiceUnavailable)
			return
		}
		if err := rdb.Ping(checkCtx).Err(); err != nil {
			http.Error(w, "redis unhealthy", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"healthy","timestamp":"%s"}`, time.Now().UTC().Format(time.RFC3339))
	})

	httpMux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"status":"ready"}`)
	})

	// Apply security headers middleware
	handler := hardening.SecurityHeaders(cfg.Env)(httpMux)
	handler = hardening.CacheControl()(handler)

	httpServer := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler:      handler,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 120 * time.Second, // increased for SSE streams
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		slog.Info("HTTP server listening", "port", cfg.HTTPPort)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server failed", "error", err)
			os.Exit(1)
		}
	}()

	// ── Graceful Shutdown ───────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit

	slog.Info("shutting down gracefully", "signal", sig.String())

	// 1. Stop background workers
	workerCancel()
	slog.Info("background workers stopped")

	// 2. Stop accepting new gRPC connections, finish existing ones
	grpcServer.GracefulStop()
	slog.Info("gRPC server stopped")

	// 3. Shutdown HTTP server with timeout
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server forced shutdown", "error", err)
	}
	slog.Info("HTTP server stopped")

	slog.Info("AttendSync backend shutdown complete")
}

// icsScheduleRepoAdapter adapts *repository.ScheduleRepo to the interface
// expected by ics.StartAutoOpenWorker (which uses its own lightweight
// ScheduleWindow type to avoid an import cycle with the repository package).
type icsScheduleRepoAdapter struct {
	repo *repository.ScheduleRepo
}

func (a icsScheduleRepoAdapter) GetSchedulesStartingBetween(ctx context.Context, from, to time.Time) ([]ics.ScheduleWindow, error) {
	rows, err := a.repo.GetSchedulesStartingBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	windows := make([]ics.ScheduleWindow, 0, len(rows))
	for _, r := range rows {
		windows = append(windows, ics.ScheduleWindow{
			ScheduleID:  r.ScheduleID,
			ProfessorID: r.ProfessorID,
			CourseCode:  r.CourseCode,
			StartTime:   r.StartTime,
		})
	}
	return windows, nil
}
