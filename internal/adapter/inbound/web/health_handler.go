package web

import (
	"context"
	"net/http"
)

// DBHealthChecker checks metadata database liveness.
type DBHealthChecker interface {
	Ping(ctx context.Context) error
}

// HealthHandler handles /health and /health/ready.
type HealthHandler struct {
	dbChecker DBHealthChecker
}

// NewHealthHandler creates a HealthHandler.
func NewHealthHandler(dbChecker DBHealthChecker) *HealthHandler {
	return &HealthHandler{dbChecker: dbChecker}
}

// Health handles GET /health.
func (h *HealthHandler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "UP"})
}

// Ready handles GET /health/ready.
func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	dbHealthy := h.dbChecker != nil && h.dbChecker.Ping(r.Context()) == nil

	checks := map[string]any{
		"database": "DOWN",
		"storage":  "NOT_CHECKED",
		"status":   "DOWN",
	}
	status := http.StatusServiceUnavailable
	if dbHealthy {
		checks["database"] = "UP"
		checks["status"] = "UP"
		status = http.StatusOK
	}
	writeJSON(w, status, checks)
}
