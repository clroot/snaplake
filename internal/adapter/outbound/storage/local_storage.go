package storage

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/clroot/snaplake/internal/domain"
)

// LocalStorage implements port.StorageProvider on the local filesystem.
type LocalStorage struct {
	root string
}

// NewLocalStorage creates a LocalStorage rooted at basePath.
func NewLocalStorage(basePath string) (*LocalStorage, error) {
	abs, err := filepath.Abs(filepath.Clean(basePath))
	if err != nil {
		return nil, fmt.Errorf("resolve local storage path: %w", err)
	}
	return &LocalStorage{root: abs}, nil
}

func (l *LocalStorage) safePath(path string) (string, error) {
	relInput := filepath.FromSlash(path)
	if filepath.IsAbs(relInput) {
		return "", domain.NewBadRequestError(fmt.Sprintf("Path traversal detected: %s", path))
	}
	resolved := filepath.Clean(filepath.Join(l.root, relInput))
	rel, err := filepath.Rel(l.root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.NewBadRequestError(fmt.Sprintf("Path traversal detected: %s", path))
	}
	return resolved, nil
}

// Write writes data to path, creating parent directories as needed.
func (l *LocalStorage) Write(_ context.Context, path string, data []byte) error {
	target, err := l.safePath(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

// Read reads the entire file at path.
func (l *LocalStorage) Read(_ context.Context, path string) ([]byte, error) {
	target, err := l.safePath(path)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(target)
}

// List returns relative slash-separated file paths under prefix.
func (l *LocalStorage) List(_ context.Context, prefix string) ([]string, error) {
	dir, err := l.safePath(prefix)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return []string{}, nil
	}

	result := make([]string, 0)
	walkErr := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(l.root, p)
		if relErr != nil {
			return relErr
		}
		result = append(result, filepath.ToSlash(rel))
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return result, nil
}

// Delete removes the file at path if it exists.
func (l *LocalStorage) Delete(_ context.Context, path string) error {
	target, err := l.safePath(path)
	if err != nil {
		return err
	}
	err = os.Remove(target)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// DeleteAll removes everything under prefix.
func (l *LocalStorage) DeleteAll(_ context.Context, prefix string) error {
	dir, err := l.safePath(prefix)
	if err != nil {
		return err
	}
	if dir == l.root {
		return domain.NewBadRequestError("Refusing to delete storage root")
	}
	return os.RemoveAll(dir)
}

// Exists checks whether path exists.
func (l *LocalStorage) Exists(_ context.Context, path string) (bool, error) {
	target, err := l.safePath(path)
	if err != nil {
		return false, err
	}
	_, statErr := os.Stat(target)
	if os.IsNotExist(statErr) {
		return false, nil
	}
	if statErr != nil {
		return false, statErr
	}
	return true, nil
}

// GetURI returns the absolute filesystem path for DuckDB.
func (l *LocalStorage) GetURI(_ context.Context, path string) (string, error) {
	return l.safePath(path)
}

// TestConnection verifies write/delete permissions inside root.
func (l *LocalStorage) TestConnection(_ context.Context) (bool, error) {
	if err := os.MkdirAll(l.root, 0o755); err != nil {
		return false, nil
	}
	testFile := filepath.Join(l.root, ".snaplake-test")
	if err := os.WriteFile(testFile, []byte{1}, 0o644); err != nil {
		return false, nil
	}
	_ = os.Remove(testFile)
	return true, nil
}

// DownloadToFile copies the file at path to destination.
func (l *LocalStorage) DownloadToFile(ctx context.Context, path, destination string) error {
	data, err := l.Read(ctx, path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	return os.WriteFile(destination, data, 0o644)
}
