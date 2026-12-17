package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/clroot/snaplake/internal/adapter/inbound/cli"
	"github.com/clroot/snaplake/internal/adapter/inbound/scheduler"
	"github.com/clroot/snaplake/internal/adapter/inbound/web"
	"github.com/clroot/snaplake/internal/adapter/outbound/crypto"
	"github.com/clroot/snaplake/internal/adapter/outbound/database"
	"github.com/clroot/snaplake/internal/adapter/outbound/persistence"
	"github.com/clroot/snaplake/internal/adapter/outbound/query"
	"github.com/clroot/snaplake/internal/adapter/outbound/storage"
	"github.com/clroot/snaplake/internal/application/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	if err := run(); err != nil {
		slog.Error("Snaplake failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	dataDir := envOrDefault("SNAPLAKE_DATA_DIR", "./data")
	portStr := envOrDefault("SNAPLAKE_PORT", "8080")
	jwtSecret := os.Getenv("SNAPLAKE_JWT_SECRET")
	jwtExpHours := envIntOrDefault("SNAPLAKE_JWT_EXPIRATION_HOURS", 24)
	encKey := os.Getenv("SNAPLAKE_ENCRYPTION_KEY")
	activeProfiles := os.Getenv("SNAPLAKE_ENV")
	if activeProfiles == "" {
		activeProfiles = os.Getenv("SPRING_PROFILES_ACTIVE")
	}

	aesEnc, err := crypto.NewAESEncryption(encKey, activeProfiles)
	if err != nil {
		return err
	}
	passwordHasher := crypto.NewArgon2Hasher()
	jwtProvider, err := crypto.NewJWTProvider(jwtSecret, jwtExpHours)
	if err != nil {
		return err
	}

	sqliteDB, err := persistence.OpenSQLite(dataDir)
	if err != nil {
		return err
	}
	defer sqliteDB.Close()

	userRepo := persistence.NewUserRepo(sqliteDB)
	dsRepo := persistence.NewDatasourceRepo(sqliteDB)
	storageConfigRepo := persistence.NewStorageConfigRepo(sqliteDB, aesEnc)
	snapshotRepo := persistence.NewSnapshotRepo(sqliteDB)

	ctx := context.Background()
	if err := storageConfigRepo.MigratePlaintextSecrets(ctx); err != nil {
		return err
	}

	storageManager := storage.NewStorageManager(storageConfigRepo, dataDir)
	dialectRegistry := database.NewDialectRegistry(
		database.NewPostgresDialect(),
		database.NewMySQLDialect(),
	)
	parquetWriter := database.NewDuckDBParquetWriter()
	queryEngine := query.NewDuckDBQueryEngine()

	authService := service.NewAuthService(userRepo, jwtProvider, passwordHasher)
	setupService := service.NewSetupService(userRepo, storageConfigRepo, passwordHasher)
	snapshotService := service.NewSnapshotService(dsRepo, snapshotRepo, storageManager, dialectRegistry, aesEnc, parquetWriter)
	snapshotScheduler := scheduler.NewSnapshotScheduler(snapshotService, dsRepo)
	datasourceService := service.NewDatasourceService(dsRepo, aesEnc, dialectRegistry, snapshotScheduler)
	queryService := service.NewQueryService(queryEngine, snapshotRepo, storageConfigRepo, storageManager)
	compareService := service.NewCompareService(queryEngine, snapshotRepo, storageConfigRepo, storageManager)
	storageSettingsService := service.NewStorageSettingsService(storageConfigRepo, storageManager)

	cliHandler := cli.NewCLI(snapshotService, dsRepo, setupService, os.Stdout)
	handled, err := cliHandler.Run(ctx, os.Args[1:])
	if err != nil {
		return err
	}
	if handled {
		return nil
	}

	recoveryAdapter := scheduler.NewSnapshotRecovery(snapshotService)
	recoveryAdapter.RecoverOnStartup(ctx)

	if err := snapshotScheduler.Initialize(ctx); err != nil {
		return err
	}
	snapshotScheduler.Start()
	defer snapshotScheduler.Stop()

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	recoveryAdapter.StartStaleRecovery(bgCtx)

	router := web.NewRouter(web.RouterDeps{
		TokenProvider:     jwtProvider,
		UserRepo:          userRepo,
		HealthHandler:     web.NewHealthHandler(sqliteDB),
		SetupHandler:      web.NewSetupHandler(setupService, setupService, storageManager),
		AuthHandler:       web.NewAuthHandler(authService, authService),
		DatasourceHandler: web.NewDatasourceHandler(datasourceService, datasourceService, datasourceService, datasourceService, datasourceService, datasourceService),
		SnapshotHandler:   web.NewSnapshotHandler(snapshotService, snapshotService, snapshotService, snapshotService),
		QueryHandler:      web.NewQueryHandler(queryService, queryService, queryService),
		CompareHandler:    web.NewCompareHandler(compareService, compareService, compareService, compareService, compareService),
		StorageHandler:    web.NewStorageHandler(storageSettingsService, storageSettingsService, storageSettingsService, storageManager),
	})

	server := &http.Server{
		Addr:              ":" + portStr,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("Snaplake server starting", "port", portStr, "dataDir", dataDir)
		if serveErr := server.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case serveErr := <-errCh:
		return serveErr
	case sig := <-sigCh:
		slog.Info("Shutting down server", "signal", sig.String())
		bgCancel()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return parsed
}
