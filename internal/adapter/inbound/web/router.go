package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
)

// RouterDeps holds all dependencies required to build the HTTP router.
type RouterDeps struct {
	TokenProvider     port.TokenProvider
	UserRepo          port.UserRepository
	HealthHandler     *HealthHandler
	SetupHandler      *SetupHandler
	AuthHandler       *AuthHandler
	DatasourceHandler *DatasourceHandler
	SnapshotHandler   *SnapshotHandler
	QueryHandler      *QueryHandler
	CompareHandler    *CompareHandler
	StorageHandler    *StorageHandler
	SPAHandler        http.Handler
}

// NewRouter constructs the HTTP handler with all API routes, SPA fallback, and middlewares.
func NewRouter(deps RouterDeps) http.Handler {
	mux := http.NewServeMux()

	// Health
	mux.HandleFunc("GET /health", deps.HealthHandler.Health)
	mux.HandleFunc("GET /health/ready", deps.HealthHandler.Ready)

	// Setup
	mux.HandleFunc("GET /api/setup/status", deps.SetupHandler.GetStatus)
	mux.HandleFunc("POST /api/setup/initialize", deps.SetupHandler.Initialize)
	mux.HandleFunc("POST /api/setup/test-storage", deps.SetupHandler.TestStorage)

	// Auth
	mux.HandleFunc("POST /api/auth/login", deps.AuthHandler.Login)
	mux.HandleFunc("POST /api/auth/change-password", deps.AuthHandler.ChangePassword)

	// Datasources
	mux.HandleFunc("GET /api/datasources", deps.DatasourceHandler.GetAll)
	mux.HandleFunc("POST /api/datasources", deps.DatasourceHandler.Register)
	mux.HandleFunc("GET /api/datasources/{id}", deps.DatasourceHandler.GetByID)
	mux.HandleFunc("PUT /api/datasources/{id}", deps.DatasourceHandler.Update)
	mux.HandleFunc("DELETE /api/datasources/{id}", deps.DatasourceHandler.Delete)
	mux.HandleFunc("POST /api/datasources/{id}/test", deps.DatasourceHandler.TestConnection)
	mux.HandleFunc("GET /api/datasources/{id}/tables", deps.DatasourceHandler.ListTables)

	// Snapshots
	mux.HandleFunc("GET /api/snapshots", deps.SnapshotHandler.GetAll)
	mux.HandleFunc("GET /api/snapshots/{id}", deps.SnapshotHandler.GetByID)
	mux.HandleFunc("DELETE /api/snapshots/{id}", deps.SnapshotHandler.Delete)
	mux.HandleFunc("PATCH /api/snapshots/{id}/metadata", deps.SnapshotHandler.UpdateMetadata)
	mux.HandleFunc("POST /api/datasources/{id}/snapshot", deps.SnapshotHandler.TriggerSnapshot)

	// Query & Schema
	mux.HandleFunc("POST /api/query", deps.QueryHandler.ExecuteQuery)
	mux.HandleFunc("GET /api/snapshots/{snapshotId}/schema", deps.QueryHandler.DescribeAllTables)
	mux.HandleFunc("GET /api/snapshots/{snapshotId}/tables/{tableName}/schema", deps.QueryHandler.DescribeTable)
	mux.HandleFunc("GET /api/snapshots/{snapshotId}/tables/{tableName}/preview", deps.QueryHandler.PreviewTable)

	// Compare
	mux.HandleFunc("POST /api/compare/stats", deps.CompareHandler.CompareStats)
	mux.HandleFunc("POST /api/compare/rows", deps.CompareHandler.CompareRows)
	mux.HandleFunc("POST /api/compare/unified-diff", deps.CompareHandler.UnifiedDiff)
	mux.HandleFunc("POST /api/compare/schema", deps.CompareHandler.CompareSchema)
	mux.HandleFunc("POST /api/compare/diff", deps.CompareHandler.CompareDiff)

	// Storage
	mux.HandleFunc("GET /api/storage", deps.StorageHandler.GetSettings)
	mux.HandleFunc("PUT /api/storage", deps.StorageHandler.UpdateSettings)
	mux.HandleFunc("POST /api/storage/test", deps.StorageHandler.TestConnection)
	mux.HandleFunc("GET /api/storage/cache", deps.StorageHandler.GetCacheStatus)
	mux.HandleFunc("DELETE /api/storage/cache", deps.StorageHandler.ClearCache)

	// SPA fallback
	spa := deps.SPAHandler
	if spa == nil {
		spa = NewSPAHandler()
	}
	mux.Handle("/", spa)

	var handler http.Handler = mux
	handler = jwtAuthMiddleware(deps.TokenProvider, deps.UserRepo)(handler)
	handler = requestLoggingMiddleware(handler)
	handler = recoveryMiddleware(handler)
	return handler
}
