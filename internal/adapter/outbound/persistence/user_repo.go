package persistence

import (
	"context"
	"database/sql"
	"errors"

	"github.com/clroot/snaplake/internal/domain"
)

// UserRepo implements port.UserRepository backed by SQLite.
type UserRepo struct {
	db *SQLiteDB
}

// NewUserRepo creates a UserRepo.
func NewUserRepo(db *SQLiteDB) *UserRepo {
	return &UserRepo{db: db}
}

// Save inserts or updates a user.
func (r *UserRepo) Save(ctx context.Context, user *domain.User) (*domain.User, error) {
	err := r.db.WithWriteTx(ctx, "save user "+user.ID.String(), func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `
			INSERT INTO users (id, username, password_hash, role, created_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				username = excluded.username,
				password_hash = excluded.password_hash,
				role = excluded.role,
				created_at = excluded.created_at
		`,
			user.ID.String(),
			user.Username,
			user.PasswordHash,
			string(user.Role),
			formatInstant(user.CreatedAt),
		)
		return execErr
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// FindByUsername loads a user by username or returns nil if not found.
func (r *UserRepo) FindByUsername(ctx context.Context, username string) (*domain.User, error) {
	var (
		idStr        string
		uname        string
		passwordHash string
		roleStr      string
		createdAtStr string
	)
	err := r.db.DB.QueryRowContext(ctx, `
		SELECT id, username, password_hash, role, created_at
		FROM users
		WHERE username = ?
	`, username).Scan(&idStr, &uname, &passwordHash, &roleStr, &createdAtStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	createdAt, err := parseInstant(createdAtStr)
	if err != nil {
		return nil, err
	}
	return domain.ReconstituteUser(
		domain.UserID(idStr),
		uname,
		passwordHash,
		domain.UserRole(roleStr),
		createdAt,
	), nil
}

// ExistsAny returns true if at least one user row exists.
func (r *UserRepo) ExistsAny(ctx context.Context) (bool, error) {
	var count int
	if err := r.db.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}
