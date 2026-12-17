package persistence_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/clroot/snaplake/internal/adapter/outbound/crypto"
	"github.com/clroot/snaplake/internal/adapter/outbound/persistence"
	"github.com/clroot/snaplake/internal/domain"
)

func openTestSQLite(t *testing.T) *persistence.SQLiteDB {
	t.Helper()
	db, err := persistence.OpenSQLite(t.TempDir())
	if err != nil {
		t.Fatalf("open test sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSQLitePragmasAndUserDatasourceRepos(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)

	var journalMode string
	if err := db.DB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("pragma journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var busyTimeout int
	if err := db.DB.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("pragma busy_timeout: %v", err)
	}
	if busyTimeout != 1000 {
		t.Fatalf("expected busy_timeout=1000, got %d", busyTimeout)
	}

	userRepo := persistence.NewUserRepo(db)
	if exists, err := userRepo.ExistsAny(ctx); err != nil || exists {
		t.Fatalf("expected empty user repo: exists=%v err=%v", exists, err)
	}

	u, err := domain.NewUser("admin", "$argon2id$hash")
	if err != nil {
		t.Fatalf("new user: %v", err)
	}
	if _, err := userRepo.Save(ctx, u); err != nil {
		t.Fatalf("save user: %v", err)
	}
	found, err := userRepo.FindByUsername(ctx, "admin")
	if err != nil || found == nil || found.ID != u.ID {
		t.Fatalf("find user failed: found=%+v err=%v", found, err)
	}

	dsRepo := persistence.NewDatasourceRepo(db)
	cron := "0 0 * * *"
	ds, err := domain.NewDatasource(
		"pg-main",
		domain.DatabaseTypePostgreSQL,
		"db.local",
		5432,
		"app",
		"postgres",
		"enc-pass",
		[]string{"public", "analytics"},
		&cron,
		domain.RetentionPolicy{DailyMaxCount: 7, MonthlyMaxCount: 12},
		map[string][]string{"public": {"users", "orders"}},
	)
	if err != nil {
		t.Fatalf("new datasource: %v", err)
	}
	if _, err := dsRepo.Save(ctx, ds); err != nil {
		t.Fatalf("save datasource: %v", err)
	}
	loadedDS, err := dsRepo.FindByID(ctx, ds.ID)
	if err != nil || loadedDS == nil || loadedDS.Name != "pg-main" || len(loadedDS.IncludedTables["public"]) != 2 {
		t.Fatalf("load datasource mismatch: %+v err=%v", loadedDS, err)
	}
	enabled, err := dsRepo.FindAllEnabled(ctx)
	if err != nil || len(enabled) != 1 {
		t.Fatalf("find enabled failed: len=%d err=%v", len(enabled), err)
	}
}

func TestStorageConfigRepoAndPlaintextMigration(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	enc, err := crypto.NewAESEncryption("test-encryption-key-123456", "")
	if err != nil {
		t.Fatalf("aes init: %v", err)
	}
	repo := persistence.NewStorageConfigRepo(db, enc)

	// Simulate legacy unencrypted row
	_, err = db.DB.ExecContext(ctx, `
		INSERT INTO storage_config (id, type, s3_bucket, s3_region, s3_access_key, s3_secret_key, updated_at)
		VALUES (1, 'S3', 'my-bucket', 'us-east-1', 'plain-ak', 'plain-sk', '2026-01-01T00:00:00Z')
	`)
	if err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	if err := repo.MigratePlaintextSecrets(ctx); err != nil {
		t.Fatalf("migrate secrets: %v", err)
	}

	var rawAK, rawSK string
	if err := db.DB.QueryRowContext(ctx, "SELECT s3_access_key, s3_secret_key FROM storage_config WHERE id = 1").Scan(&rawAK, &rawSK); err != nil {
		t.Fatalf("read raw secrets: %v", err)
	}
	if rawAK == "plain-ak" || rawSK == "plain-sk" {
		t.Fatal("expected secrets to be encrypted after migration")
	}

	cfg, err := repo.Find(ctx)
	if err != nil || cfg == nil {
		t.Fatalf("find storage config: %v", err)
	}
	if *cfg.S3AccessKey != "plain-ak" || *cfg.S3SecretKey != "plain-sk" {
		t.Fatalf("expected decrypted values, got ak=%q sk=%q", *cfg.S3AccessKey, *cfg.S3SecretKey)
	}
}

func TestSnapshotRepoAndConcurrencyRetry(t *testing.T) {
	ctx := context.Background()
	db := openTestSQLite(t)
	dsRepo := persistence.NewDatasourceRepo(db)
	snapRepo := persistence.NewSnapshotRepo(db)

	ds, _ := domain.NewDatasource("ds-conc", domain.DatabaseTypePostgreSQL, "localhost", 5432, "db", "u", "p", []string{"public"}, nil, domain.RetentionPolicy{}, nil)
	if _, err := dsRepo.Save(ctx, ds); err != nil {
		t.Fatalf("save ds: %v", err)
	}

	snap := domain.StartSnapshot(ds.ID, ds.Name, domain.SnapshotTypeDaily, "2026-12-17")
	if _, err := snapRepo.Save(ctx, snap); err != nil {
		t.Fatalf("save initial snapshot: %v", err)
	}
	_ = snap.AddTable(domain.TableMeta{
		Schema:      "public",
		Table:       "users",
		RowCount:    42,
		SizeBytes:   512,
		StoragePath: "ds-conc/daily/2026-12-17/id/public.users.parquet",
		PrimaryKeys: []string{"id"},
	})
	_ = snap.Complete()
	snap.UpdateTags([]string{"release", "v1"})
	memo := "pre-deploy"
	snap.UpdateMemo(&memo)

	// Hold an explicit SQLite write lock for 250ms so Save must retry after SQLITE_BUSY
	lockConn, err := db.DB.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire lock conn: %v", err)
	}
	if _, err := lockConn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		_ = lockConn.Close()
		t.Fatalf("begin immediate: %v", err)
	}

	var wg sync.WaitGroup
	var saveErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, saveErr = snapRepo.Save(ctx, snap)
	}()

	time.Sleep(250 * time.Millisecond)
	if _, err := lockConn.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatalf("rollback lock: %v", err)
	}
	_ = lockConn.Close()
	wg.Wait()

	if saveErr != nil {
		t.Fatalf("expected save to succeed after lock release, got: %v", saveErr)
	}

	loaded, err := snapRepo.FindByID(ctx, snap.ID)
	if err != nil || loaded == nil {
		t.Fatalf("find snapshot: %v", err)
	}
	if loaded.Status != domain.SnapshotStatusCompleted || len(loaded.Tables) != 1 || len(loaded.Tags) != 2 || *loaded.Memo != "pre-deploy" {
		t.Fatalf("unexpected loaded snapshot: %+v", loaded)
	}
	if loaded.Tables[0].PrimaryKeys[0] != "id" {
		t.Fatalf("expected PK [id], got %v", loaded.Tables[0].PrimaryKeys)
	}

	if err := snapRepo.DeleteByID(ctx, snap.ID); err != nil {
		t.Fatalf("delete snapshot: %v", err)
	}
	afterDelete, err := snapRepo.FindByID(ctx, snap.ID)
	if err != nil || afterDelete != nil {
		t.Fatalf("expected nil after delete, got %+v err=%v", afterDelete, err)
	}

	var tableCount int
	if err := db.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM snapshot_tables WHERE snapshot_id = ?", snap.ID.String()).Scan(&tableCount); err != nil && err != sql.ErrNoRows {
		t.Fatalf("check snapshot_tables: %v", err)
	}
	if tableCount != 0 {
		t.Fatalf("expected 0 snapshot_tables after delete, got %d", tableCount)
	}
}
