package domain

import (
	"strings"
	"time"
)

// UserRole defines authorization roles for users.
type UserRole string

const (
	UserRoleAdmin UserRole = "ADMIN"
)

// User represents an authenticated user in the system.
type User struct {
	ID           UserID
	Username     string
	PasswordHash string
	Role         UserRole
	CreatedAt    time.Time
}

// NewUser creates a new User with a generated ID and ADMIN role.
func NewUser(username, passwordHash string) (*User, error) {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return nil, NewBadRequestError("Username must not be blank")
	}
	return &User{
		ID:           NewUserID(),
		Username:     trimmed,
		PasswordHash: passwordHash,
		Role:         UserRoleAdmin,
		CreatedAt:    time.Now().UTC(),
	}, nil
}

// ReconstituteUser rebuilds a User from persisted storage.
func ReconstituteUser(id UserID, username, passwordHash string, role UserRole, createdAt time.Time) *User {
	return &User{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    createdAt,
	}
}
