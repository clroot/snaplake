package storage_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/clroot/snaplake/internal/adapter/outbound/storage"
	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

func TestLocalStorage(t *testing.T) {
	ctx := context.Background()
	ls, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("new local storage: %v", err)
	}

	if ok, err := ls.TestConnection(ctx); err != nil || !ok {
		t.Fatalf("testConnection failed: ok=%v err=%v", ok, err)
	}

	if err := ls.Write(ctx, "ds1/daily/2026-12-17/s1/public.users.parquet", []byte("parquet-bytes")); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	exists, err := ls.Exists(ctx, "ds1/daily/2026-12-17/s1/public.users.parquet")
	if err != nil || !exists {
		t.Fatalf("expected file to exist: exists=%v err=%v", exists, err)
	}

	data, err := ls.Read(ctx, "ds1/daily/2026-12-17/s1/public.users.parquet")
	if err != nil || string(data) != "parquet-bytes" {
		t.Fatalf("read mismatch: %q err=%v", string(data), err)
	}

	listed, err := ls.List(ctx, "ds1")
	if err != nil || len(listed) != 1 || listed[0] != "ds1/daily/2026-12-17/s1/public.users.parquet" {
		t.Fatalf("list mismatch: %v err=%v", listed, err)
	}

	// Path traversal blocked
	if _, err := ls.GetURI(ctx, "../escape.parquet"); err == nil {
		t.Fatal("expected path traversal error")
	}

	if err := ls.DeleteAll(ctx, "ds1"); err != nil {
		t.Fatalf("deleteAll failed: %v", err)
	}
	exists, _ = ls.Exists(ctx, "ds1/daily/2026-12-17/s1/public.users.parquet")
	if exists {
		t.Fatal("expected file deleted after DeleteAll")
	}
}

type countingRemoteStorage struct {
	*storage.LocalStorage
	downloads atomic.Int32
}

func (c *countingRemoteStorage) DownloadToFile(ctx context.Context, path, destination string) error {
	c.downloads.Add(1)
	return c.LocalStorage.DownloadToFile(ctx, path, destination)
}

func TestCachingStorage(t *testing.T) {
	ctx := context.Background()
	remoteBase := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "cache")

	ls, _ := storage.NewLocalStorage(remoteBase)
	remote := &countingRemoteStorage{LocalStorage: ls}
	_ = remote.Write(ctx, "ds1/a.parquet", []byte("cached-data"))

	cs, err := storage.NewCachingStorage(remote, cacheDir)
	if err != nil {
		t.Fatalf("new caching storage: %v", err)
	}

	// Concurrent GetURI calls for the same key should trigger only 1 download
	var wg sync.WaitGroup
	uris := make([]string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			u, gErr := cs.GetURI(ctx, "ds1/a.parquet")
			if gErr != nil {
				t.Errorf("GetURI failed: %v", gErr)
			}
			uris[idx] = u
		}(i)
	}
	wg.Wait()

	if remote.downloads.Load() != 1 {
		t.Fatalf("expected singleflight 1 download, got %d", remote.downloads.Load())
	}
	gotBytes, err := os.ReadFile(uris[0])
	if err != nil || string(gotBytes) != "cached-data" {
		t.Fatalf("cached file content mismatch: %q err=%v", string(gotBytes), err)
	}

	info, err := cs.GetCacheInfo()
	if err != nil || info.FileCount != 1 || info.TotalSizeBytes != int64(len("cached-data")) {
		t.Fatalf("unexpected cache info: %+v err=%v", info, err)
	}

	if err := cs.ClearCache(); err != nil {
		t.Fatalf("clear cache failed: %v", err)
	}
	info2, _ := cs.GetCacheInfo()
	if info2.FileCount != 0 {
		t.Fatalf("expected 0 cached files after clear, got %d", info2.FileCount)
	}
}

func TestSMBStorageURIAndValidation(t *testing.T) {
	ctx := context.Background()
	basePath := "snaplake"
	smb, err := storage.NewSMBStorage("nas.local", "snapshots", nil, &basePath, nil, nil, nil)
	if err != nil {
		t.Fatalf("new smb storage: %v", err)
	}

	uri, err := smb.GetURI(ctx, "ds1/daily/file.parquet")
	if err != nil || uri != "smb://nas.local/snapshots/snaplake/ds1/daily/file.parquet" {
		t.Fatalf("unexpected SMB URI: %q err=%v", uri, err)
	}

	customPort := 1445
	smb2, err := storage.NewSMBStorage("nas.local", "snapshots", &customPort, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("new smb storage custom port: %v", err)
	}
	uri2, err := smb2.GetURI(ctx, "file.parquet")
	if err != nil || uri2 != "smb://nas.local:1445/snapshots/file.parquet" {
		t.Fatalf("unexpected custom port SMB URI: %q err=%v", uri2, err)
	}

	if _, err := smb.GetURI(ctx, "../escape.parquet"); err == nil {
		t.Fatal("expected path traversal error")
	}

	normalizedURI, err := smb.GetURI(ctx, "daily/tmp/../file.parquet")
	if err != nil || normalizedURI != "smb://nas.local/snapshots/snaplake/daily/file.parquet" {
		t.Fatalf("unexpected normalized SMB URI: %q err=%v", normalizedURI, err)
	}
}

type staticConfigRepo struct {
	cfg *domain.StorageConfig
}

func (s *staticConfigRepo) Save(_ context.Context, cfg *domain.StorageConfig) (*domain.StorageConfig, error) {
	s.cfg = cfg
	return cfg, nil
}

func (s *staticConfigRepo) Find(_ context.Context) (*domain.StorageConfig, error) {
	return s.cfg, nil
}

func TestStorageManagerFallbackAndRefresh(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	repo := &staticConfigRepo{}
	mgr := storage.NewStorageManager(repo, dataDir)

	// Compile-time check that StorageManager implements port.StorageManager
	var _ port.StorageManager = mgr

	if ok, err := mgr.TestConnection(ctx); err != nil || !ok {
		t.Fatalf("expected default local storage connection to succeed, ok=%v err=%v", ok, err)
	}

	customDir := filepath.Join(t.TempDir(), "custom")
	cfg, _ := domain.NewLocalStorageConfig(customDir)
	_, _ = repo.Save(ctx, cfg)
	mgr.Refresh()

	uri, err := mgr.GetURI(ctx, "x.parquet")
	if err != nil || uri != filepath.Join(customDir, "x.parquet") {
		t.Fatalf("expected updated local path URI, got %q err=%v", uri, err)
	}
}
