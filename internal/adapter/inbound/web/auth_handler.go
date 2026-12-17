package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
)

// AuthHandler handles /api/auth/* endpoints.
type AuthHandler struct {
	loginUseCase          port.LoginUseCase
	changePasswordUseCase port.ChangePasswordUseCase
}

// NewAuthHandler creates an AuthHandler.
func NewAuthHandler(
	loginUseCase port.LoginUseCase,
	changePasswordUseCase port.ChangePasswordUseCase,
) *AuthHandler {
	return &AuthHandler{
		loginUseCase:          loginUseCase,
		changePasswordUseCase: changePasswordUseCase,
	}
}

// Login handles POST /api/auth/login.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	result, err := h.loginUseCase.Login(r.Context(), port.LoginCommand{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, LoginResponse{
		Token:     result.Token,
		ExpiresAt: result.ExpiresAt,
	})
}

// ChangePassword handles POST /api/auth/change-password.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req ChangePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	username, ok := UsernameFromContext(r.Context())
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	err := h.changePasswordUseCase.ChangePassword(r.Context(), port.ChangePasswordCommand{
		Username:        username,
		CurrentPassword: req.CurrentPassword,
		NewPassword:     req.NewPassword,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
