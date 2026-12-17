package service

import (
	"context"
	"log/slog"
	"regexp"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

var controlCharsRegex = regexp.MustCompile(`[\x00-\x1f\x7f]`)

const maxLogValueLength = 100

// AuthService implements LoginUseCase and ChangePasswordUseCase.
type AuthService struct {
	userRepo       port.UserRepository
	tokenProvider  port.TokenProvider
	passwordHasher port.PasswordHasher
}

// NewAuthService creates an AuthService.
func NewAuthService(
	userRepo port.UserRepository,
	tokenProvider port.TokenProvider,
	passwordHasher port.PasswordHasher,
) *AuthService {
	return &AuthService{
		userRepo:       userRepo,
		tokenProvider:  tokenProvider,
		passwordHasher: passwordHasher,
	}
}

// Login authenticates a user and returns a signed JWT token.
func (s *AuthService) Login(ctx context.Context, cmd port.LoginCommand) (*port.TokenResult, error) {
	user, err := s.userRepo.FindByUsername(ctx, cmd.Username)
	if err != nil {
		return nil, err
	}
	if user == nil {
		slog.Warn("Login failed", "username", sanitizeLogValue(cmd.Username))
		return nil, domain.NewInvalidCredentialsError()
	}

	ok, err := s.passwordHasher.Verify(cmd.Password, user.PasswordHash)
	if err != nil || !ok {
		slog.Warn("Login failed", "username", sanitizeLogValue(cmd.Username))
		return nil, domain.NewInvalidCredentialsError()
	}

	token, expiresAt, err := s.tokenProvider.GenerateToken(user.Username)
	if err != nil {
		return nil, err
	}

	return &port.TokenResult{
		Token:     token,
		ExpiresAt: expiresAt,
	}, nil
}

// ChangePassword updates the password for the authenticated user after verifying the current password.
func (s *AuthService) ChangePassword(ctx context.Context, cmd port.ChangePasswordCommand) error {
	user, err := s.userRepo.FindByUsername(ctx, cmd.Username)
	if err != nil {
		return err
	}
	if user == nil {
		slog.Warn("Password change failed", "username", sanitizeLogValue(cmd.Username))
		return domain.NewInvalidCredentialsError()
	}

	ok, err := s.passwordHasher.Verify(cmd.CurrentPassword, user.PasswordHash)
	if err != nil || !ok {
		slog.Warn("Password change failed", "username", sanitizeLogValue(cmd.Username))
		return domain.NewInvalidCredentialsError()
	}

	newHash, err := s.passwordHasher.Hash(cmd.NewPassword)
	if err != nil {
		return err
	}

	updated := domain.ReconstituteUser(user.ID, user.Username, newHash, user.Role, user.CreatedAt)
	_, err = s.userRepo.Save(ctx, updated)
	return err
}

func sanitizeLogValue(value string) string {
	if len(value) > maxLogValueLength {
		value = value[:maxLogValueLength]
	}
	return controlCharsRegex.ReplaceAllString(value, "")
}
