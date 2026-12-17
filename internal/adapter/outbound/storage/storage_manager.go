package storage

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// StorageManager lazily resolves and caches the configured StorageProvider, implementing port.StorageManager.
type StorageManager struct {
	repo    port.StorageConfigRepository
	dataDir string

	mu       sync.RWMutex
	delegate port.StorageProvider
}

// NewStorageManager creates a StorageManager.
func NewStorageManager(repo port.StorageConfigRepository, dataDir string) *StorageManager {
	return &StorageManager{
		repo:    repo,
		dataDir: dataDir,
	}
}

func (m *StorageManager) getDelegate(ctx context.Context) (port.StorageProvider, error) {
	m.mu.RLock()
	if m.delegate != nil {
		d := m.delegate
		m.mu.RUnlock()
		return d, nil
	}
	m.mu.RUnlock()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.delegate != nil {
		return m.delegate, nil
	}

	cfg, err := m.repo.Find(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := m.buildProvider(ctx, cfg)
	if err != nil {
		return nil, err
	}
	m.delegate = provider
	return provider, nil
}

func (m *StorageManager) buildProvider(ctx context.Context, cfg *domain.StorageConfig) (port.StorageProvider, error) {
	if cfg == nil {
		defaultPath := filepath.Join(m.dataDir, "snapshots")
		slog.Info("No storage configuration found. Using default local storage", "path", defaultPath)
		return NewLocalStorage(defaultPath)
	}

	switch cfg.Type {
	case domain.StorageTypeLocal:
		path := filepath.Join(m.dataDir, "snapshots")
		if cfg.LocalPath != nil && *cfg.LocalPath != "" {
			path = *cfg.LocalPath
		}
		slog.Info("Using local storage", "path", path)
		return NewLocalStorage(path)

	case domain.StorageTypeS3:
		slog.Info("Using S3 storage", "bucket", deref(cfg.S3Bucket), "region", deref(cfg.S3Region))
		s3Adapter, err := NewS3Storage(ctx, deref(cfg.S3Bucket), deref(cfg.S3Region), cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey)
		if err != nil {
			return nil, err
		}
		cacheDir := filepath.Join(m.dataDir, "cache", "snapshots")
		slog.Info("S3 snapshot caching enabled", "cacheDir", cacheDir)
		return NewCachingStorage(s3Adapter, cacheDir)

	case domain.StorageTypeSMB:
		slog.Info("Using SMB storage", "host", deref(cfg.SMBHost), "share", deref(cfg.SMBShare), "path", deref(cfg.SMBPath))
		smbAdapter, err := NewSMBStorage(
			deref(cfg.SMBHost),
			deref(cfg.SMBShare),
			cfg.SMBPort,
			cfg.SMBPath,
			cfg.SMBDomain,
			cfg.SMBUsername,
			cfg.SMBPassword,
		)
		if err != nil {
			return nil, err
		}
		cacheDir := filepath.Join(m.dataDir, "cache", "snapshots")
		slog.Info("SMB snapshot caching enabled", "cacheDir", cacheDir)
		return NewCachingStorage(smbAdapter, cacheDir)

	default:
		return nil, domain.NewBadRequestError("Unsupported storage type: " + string(cfg.Type))
	}
}

// Refresh clears any active cache and resets the lazy provider delegate.
func (m *StorageManager) Refresh() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if caching, ok := m.delegate.(*CachingStorage); ok {
		if err := caching.ClearCache(); err != nil {
			slog.Warn("Failed to clear cache on storage refresh", "error", err)
		}
	}
	m.delegate = nil
	slog.Info("Storage provider configuration refreshed")
}

// ClearCache clears cached remote snapshot files if caching is active.
func (m *StorageManager) ClearCache() error {
	d, err := m.getDelegate(context.Background())
	if err != nil {
		return err
	}
	if caching, ok := d.(*CachingStorage); ok {
		return caching.ClearCache()
	}
	return nil
}

// GetCacheInfo returns cache statistics if caching is active, or nil otherwise.
func (m *StorageManager) GetCacheInfo() (*port.CacheInfo, error) {
	d, err := m.getDelegate(context.Background())
	if err != nil {
		return nil, err
	}
	if caching, ok := d.(*CachingStorage); ok {
		return caching.GetCacheInfo()
	}
	return nil, nil
}

// TestAdhocConfig tests a transient storage config without persisting it (used pre-setup).
func (m *StorageManager) TestAdhocConfig(ctx context.Context, cfg *domain.StorageConfig) (bool, error) {
	switch cfg.Type {
	case domain.StorageTypeLocal:
		p, err := NewLocalStorage(deref(cfg.LocalPath))
		if err != nil {
			return false, err
		}
		return p.TestConnection(ctx)
	case domain.StorageTypeS3:
		p, err := NewS3Storage(ctx, deref(cfg.S3Bucket), deref(cfg.S3Region), cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey)
		if err != nil {
			return false, err
		}
		return p.TestConnection(ctx)
	case domain.StorageTypeSMB:
		p, err := NewSMBStorage(
			deref(cfg.SMBHost),
			deref(cfg.SMBShare),
			cfg.SMBPort,
			cfg.SMBPath,
			cfg.SMBDomain,
			cfg.SMBUsername,
			cfg.SMBPassword,
		)
		if err != nil {
			return false, err
		}
		return p.TestConnection(ctx)
	default:
		return false, domain.NewBadRequestError("Unsupported storage type: " + string(cfg.Type))
	}
}

func (m *StorageManager) Write(ctx context.Context, path string, data []byte) error {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return err
	}
	return d.Write(ctx, path, data)
}

func (m *StorageManager) Read(ctx context.Context, path string) ([]byte, error) {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return nil, err
	}
	return d.Read(ctx, path)
}

func (m *StorageManager) List(ctx context.Context, prefix string) ([]string, error) {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return nil, err
	}
	return d.List(ctx, prefix)
}

func (m *StorageManager) Delete(ctx context.Context, path string) error {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return err
	}
	return d.Delete(ctx, path)
}

func (m *StorageManager) DeleteAll(ctx context.Context, prefix string) error {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return err
	}
	return d.DeleteAll(ctx, prefix)
}

func (m *StorageManager) Exists(ctx context.Context, path string) (bool, error) {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return false, err
	}
	return d.Exists(ctx, path)
}

func (m *StorageManager) GetURI(ctx context.Context, path string) (string, error) {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return "", err
	}
	return d.GetURI(ctx, path)
}

func (m *StorageManager) TestConnection(ctx context.Context) (bool, error) {
	d, err := m.getDelegate(ctx)
	if err != nil {
		slog.Warn("Storage connection test failed while loading the configured provider", "error", err)
		return false, nil
	}
	ok, testErr := d.TestConnection(ctx)
	if testErr != nil {
		slog.Warn("Storage connection test failed", "error", testErr)
		return false, nil
	}
	return ok, nil
}

func (m *StorageManager) DownloadToFile(ctx context.Context, path, destination string) error {
	d, err := m.getDelegate(ctx)
	if err != nil {
		return err
	}
	return d.DownloadToFile(ctx, path, destination)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
