package web

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/clroot/snaplake/internal/domain"
)

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type apiErrorResponse struct {
	Success bool      `json:"success"`
	Data    any       `json:"data,omitempty"`
	Error   *apiError `json:"error,omitempty"`
}

type authErrorResponse struct {
	Error apiError `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if payload != nil {
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			slog.Warn("Failed to encode JSON response", "error", err)
		}
	}
}

func writeAuthError(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, authErrorResponse{
		Error: apiError{
			Code:    "UNAUTHORIZED",
			Message: "Authentication required",
		},
	})
}

func writeError(w http.ResponseWriter, err error) {
	var domainErr *domain.DomainError
	if errors.As(err, &domainErr) {
		status := mapDomainErrorStatus(domainErr.Code)
		slog.Warn("Domain exception", "code", domainErr.Code, "message", domainErr.Message)
		writeJSON(w, status, apiErrorResponse{
			Success: false,
			Error:   &apiError{Code: domainErr.Code, Message: domainErr.Message},
		})
		return
	}

	var valErr *domain.ValidationError
	if errors.As(err, &valErr) {
		slog.Warn("Validation error", "fields", valErr.Fields)
		writeJSON(w, http.StatusBadRequest, apiErrorResponse{
			Success: false,
			Data:    valErr.Fields,
			Error:   &apiError{Code: domain.ErrCodeValidationError, Message: valErr.Error()},
		})
		return
	}

	var badReq *domain.BadRequestError
	if errors.As(err, &badReq) {
		slog.Warn("Bad request", "message", badReq.Message)
		writeJSON(w, http.StatusBadRequest, apiErrorResponse{
			Success: false,
			Error:   &apiError{Code: domain.ErrCodeBadRequest, Message: badReq.Message},
		})
		return
	}

	slog.Error("Unexpected error", "error", err)
	writeJSON(w, http.StatusInternalServerError, apiErrorResponse{
		Success: false,
		Error:   &apiError{Code: "INTERNAL_ERROR", Message: "An unexpected error occurred"},
	})
}

func mapDomainErrorStatus(code string) int {
	switch code {
	case domain.ErrCodeSystemAlreadyInitialized:
		return http.StatusConflict
	case domain.ErrCodeDatasourceNotFound, domain.ErrCodeSnapshotNotFound:
		return http.StatusNotFound
	case domain.ErrCodeSnapshotAlreadyRunning:
		return http.StatusConflict
	case domain.ErrCodeDatasourceConnectionFailed, domain.ErrCodeStorageConnectionFailed:
		return http.StatusBadGateway
	case domain.ErrCodeInvalidCredentials:
		return http.StatusUnauthorized
	case domain.ErrCodeQueryExecutionFailed:
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return domain.NewBadRequestError("Request body is required")
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return domain.NewBadRequestError("Invalid JSON request body")
	}
	return nil
}
