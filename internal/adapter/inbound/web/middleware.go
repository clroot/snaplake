package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
)

type contextKey string

const (
	contextKeyUsername  contextKey = "username"
	contextKeyRequestID contextKey = "requestId"
)

var (
	invalidIDChars        = regexp.MustCompile(`[^a-zA-Z0-9-]`)
	staticLogPrefixes     = []string{"/assets/", "/favicon"}
	staticLogExtensions   = []string{".js", ".css", ".png", ".jpg", ".svg", ".ico", ".woff", ".woff2"}
	excludedLogExactPaths = map[string]struct{}{"/health": {}}
)

// UsernameFromContext extracts the authenticated username from ctx.
func UsernameFromContext(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(contextKeyUsername).(string)
	return u, ok && u != ""
}

type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("Recovered from HTTP handler panic", "panic", rec, "method", r.Method, "path", r.URL.Path)
				writeJSON(w, http.StatusInternalServerError, apiErrorResponse{
					Success: false,
					Error:   &apiError{Code: "INTERNAL_ERROR", Message: "An unexpected error occurred"},
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func requestLoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldSkipLogging(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		reqID := sanitizeRequestID(r.Header.Get("X-Request-Id"))
		ctx := context.WithValue(r.Context(), contextKeyRequestID, reqID)

		sw := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(sw, r.WithContext(ctx))

		elapsedMs := time.Since(start).Milliseconds()
		slog.Info("http_request",
			"requestId", reqID,
			"method", r.Method,
			"uri", r.URL.Path,
			"status", sw.status,
			"elapsedMs", elapsedMs,
		)
	})
}

func shouldSkipLogging(path string) bool {
	if _, ok := excludedLogExactPaths[path]; ok {
		return true
	}
	for _, prefix := range staticLogPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	for _, ext := range staticLogExtensions {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

func sanitizeRequestID(header string) string {
	if header == "" {
		return generateRequestID()
	}
	if len(header) > 36 {
		header = header[:36]
	}
	sanitized := invalidIDChars.ReplaceAllString(header, "")
	if sanitized == "" {
		return generateRequestID()
	}
	return sanitized
}

func generateRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func jwtAuthMiddleware(tokenProvider port.TokenProvider, userRepo port.UserRepository) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if !strings.HasPrefix(path, "/api/") ||
				strings.HasPrefix(path, "/api/setup/") ||
				path == "/api/auth/login" {
				next.ServeHTTP(w, r)
				return
			}

			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				writeAuthError(w)
				return
			}
			token := strings.TrimPrefix(authHeader, "Bearer ")
			username, ok := tokenProvider.ValidateToken(token)
			if !ok {
				writeAuthError(w)
				return
			}

			user, err := userRepo.FindByUsername(r.Context(), username)
			if err != nil || user == nil {
				writeAuthError(w)
				return
			}

			ctx := context.WithValue(r.Context(), contextKeyUsername, user.Username)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
