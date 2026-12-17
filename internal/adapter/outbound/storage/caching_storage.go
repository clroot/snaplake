package storage

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

type downloadCall struct {
	done chan struct{}
	path string
	err  error
}

// CachingStorage wraps a remote StorageProvider with local disk caching and singleflight download deduplication.
type CachingStorage struct {
	delegate port.StorageProvider
	cacheDir string

	mu       sync.Mutex
	inFlight map[string]*downloadCall
}

// NewCachingStorage creates a CachingStorage rooted at cacheDir.
func NewCachingStorage(delegate port.StorageProvider, cacheDir string) (*CachingStorage, error) {
	absDir, err := filepath.Abs(filepath.Clean(cacheDir))
	if err != nil {
		return nil, fmt.Errorf("resolve cache dir: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	return &CachingStorage{
		delegate: delegate,
		cacheDir: absDir,
		inFlight: make(map[string]*downloadCall),
	}, nil
}

func (c *CachingStorage) resolveCachePath(path string) (string, error) {
	relInput := filepath.FromSlash(path)
	if filepath.IsAbs(relInput) {
		return "", domain.NewBadRequestError(fmt.Sprintf("Path escapes cache directory: %s", path))
	}
	resolved := filepath.Clean(filepath.Join(c.cacheDir, relInput))
	rel, err := filepath.Rel(c.cacheDir, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.NewBadRequestError(fmt.Sprintf("Path escapes cache directory: %s", path))
	}
	return resolved, nil
}

func (c *CachingStorage) Write(ctx context.Context, path string, data []byte) error {
	return c.delegate.Write(ctx, path, data)
}

func (c *CachingStorage) Read(ctx context.Context, path string) ([]byte, error) {
	return c.delegate.Read(ctx, path)
}

func (c *CachingStorage) List(ctx context.Context, prefix string) ([]string, error) {
	return c.delegate.List(ctx, prefix)
}

func (c *CachingStorage) Exists(ctx context.Context, path string) (bool, error) {
	return c.delegate.Exists(ctx, path)
}

func (c *CachingStorage) TestConnection(ctx context.Context) (bool, error) {
	return c.delegate.TestConnection(ctx)
}

func (c *CachingStorage) DownloadToFile(ctx context.Context, path, destination string) error {
	return c.delegate.DownloadToFile(ctx, path, destination)
}

// GetURI returns a local cached file path, downloading once if not cached.
func (c *CachingStorage) GetURI(ctx context.Context, path string) (string, error) {
	cachedFile, err := c.resolveCachePath(path)
	if err != nil {
		return "", err
	}
	if _, statErr := os.Stat(cachedFile); statErr == nil {
		return cachedFile, nil
	}

	c.mu.Lock()
	if call, ok := c.inFlight[path]; ok {
		c.mu.Unlock()
		<-call.done
		return call.path, call.err
	}
	call := &downloadCall{done: make(chan struct{})}
	c.inFlight[path] = call
	c.mu.Unlock()

	call.path, call.err = c.downloadAndCache(ctx, path, cachedFile)

	c.mu.Lock()
	delete(c.inFlight, path)
	close(call.done)
	c.mu.Unlock()

	return call.path, call.err
}

func (c *CachingStorage) downloadAndCache(ctx context.Context, path, cachedFile string) (string, error) {
	if _, err := os.Stat(cachedFile); err == nil {
		return cachedFile, nil
	}
	if err := os.MkdirAll(filepath.Dir(cachedFile), 0o755); err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(filepath.Dir(cachedFile), ".download-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(tmpPath)

	if err := c.delegate.DownloadToFile(ctx, path, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, cachedFile); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	slog.Debug("Cached snapshot file", "path", path)
	return cachedFile, nil
}

// Delete deletes from delegate storage and removes any cached copy.
func (c *CachingStorage) Delete(ctx context.Context, path string) error {
	if err := c.delegate.Delete(ctx, path); err != nil {
		return err
	}
	cachedFile, err := c.resolveCachePath(path)
	if err != nil {
		return err
	}
	err = os.Remove(cachedFile)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// DeleteAll deletes from delegate storage and removes matching cached subtree.
func (c *CachingStorage) DeleteAll(ctx context.Context, prefix string) error {
	if err := c.delegate.DeleteAll(ctx, prefix); err != nil {
		return err
	}
	cachedDir, err := c.resolveCachePath(prefix)
	if err != nil {
		return err
	}
	if cachedDir == c.cacheDir {
		return nil
	}
	return os.RemoveAll(cachedDir)
}

// ClearCache wipes all cached files and recreates the cache directory.
func (c *CachingStorage) ClearCache() error {
	if err := os.RemoveAll(c.cacheDir); err != nil {
		return err
	}
	if err := os.MkdirAll(c.cacheDir, 0o755); err != nil {
		return err
	}
	slog.Info("Snapshot cache cleared")
	return nil
}

// GetCacheInfo returns file count and total size in bytes in the cache directory.
func (c *CachingStorage) GetCacheInfo() (*port.CacheInfo, error) {
	info, err := os.Stat(c.cacheDir)
	if os.IsNotExist(err) || (err == nil && !info.IsDir()) {
		return &port.CacheInfo{FileCount: 0, TotalSizeBytes: 0}, nil
	}
	if err != nil {
		return nil, err
	}

	var fileCount, totalSize int64
	walkErr := filepath.WalkDir(c.cacheDir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		fi, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		fileCount++
		totalSize += fi.Size()
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return &port.CacheInfo{FileCount: fileCount, TotalSizeBytes: totalSize}, nil
}
