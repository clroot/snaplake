package service_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clroot/snaplake/internal/adapter/outbound/crypto"
	"github.com/clroot/snaplake/internal/adapter/outbound/database"
	"github.com/clroot/snaplake/internal/adapter/outbound/persistence"
	"github.com/clroot/snaplake/internal/adapter/outbound/query"
	"github.com/clroot/snaplake/internal/adapter/outbound/storage"
	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/application/service"
	"github.com/clroot/snaplake/internal/domain"
	_ "modernc.org/sqlite"
)

type noopScheduler struct {
	registered []domain.DatasourceID
}

func (n *noopScheduler) Register(ds *domain.Datasource)               { n.registered = append(n.registered, ds.ID) }
func (n *noopScheduler) Unregister(_ domain.DatasourceID)              {}
func (n *noopScheduler) Reschedule(_ *domain.Datasource)               {}
func (n *noopScheduler) ListScheduled() []port.ScheduledTaskInfo       { return nil }

// sqliteTestDialect simulates an external DB dialect backed by a local SQLite file.
type sqliteTestDialect struct {
	dbPath string
	pks    map[string][]string
}

func (d *sqliteTestDialect) Type() domain.DatabaseType { return domain.DatabaseTypePostgreSQL }

func (d *sqliteTestDialect) Open(_ *domain.Datasource, _ string) (*sql.DB, error) {
	return sql.Open("sqlite", d.dbPath)
}

func (d *sqliteTestDialect) QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (d *sqliteTestDialect) ListTables(ctx context.Context, db *sql.DB, schema string) ([]port.TableInfo, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []port.TableInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, port.TableInfo{Schema: schema, Name: name})
	}
	return out, rows.Err()
}

func (d *sqliteTestDialect) ListPrimaryKeys(_ context.Context, _ *sql.DB, _, table string) ([]string, error) {
	return d.pks[table], nil
}

func (d *sqliteTestDialect) TestConnection(_ context.Context, _ *domain.Datasource, _ string) *port.ConnectionTestResult {
	return &port.ConnectionTestResult{Success: true, Message: "ok"}
}

// Override QuoteIdentifier usage in SnapshotService: SQLite doesn't have schema "public"."users" unless attached.
// So for SnapshotService tests we use schema "main" which SQLite supports as "main"."users"!

type testEnv struct {
	db                *persistence.SQLiteDB
	userRepo          *persistence.UserRepo
	dsRepo            *persistence.DatasourceRepo
	storageConfigRepo *persistence.StorageConfigRepo
	snapRepo          *persistence.SnapshotRepo
	storageMgr        *storage.StorageManager
	enc               *crypto.AESEncryption
	hasher            *crypto.Argon2Hasher
	jwt               *crypto.JWTProvider
	queryEngine       *query.DuckDBQueryEngine
	parquetWriter     *database.DuckDBParquetWriter
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	db, err := persistence.OpenSQLite(dataDir)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	enc, _ := crypto.NewAESEncryption("test-encryption-key-123456", "dev")
	hasher := crypto.NewArgon2Hasher()
	jwt, _ := crypto.NewJWTProvider("test-jwt-secret-key-for-unit-tests", 24)

	userRepo := persistence.NewUserRepo(db)
	dsRepo := persistence.NewDatasourceRepo(db)
	scRepo := persistence.NewStorageConfigRepo(db, enc)
	snapRepo := persistence.NewSnapshotRepo(db)
	sm := storage.NewStorageManager(scRepo, dataDir)

	return &testEnv{
		db:                db,
		userRepo:          userRepo,
		dsRepo:            dsRepo,
		storageConfigRepo: scRepo,
		snapRepo:          snapRepo,
		storageMgr:        sm,
		enc:               enc,
		hasher:            hasher,
		jwt:               jwt,
		queryEngine:       query.NewDuckDBQueryEngine(),
		parquetWriter:     database.NewDuckDBParquetWriter(),
	}
}

func TestSetupAndAuthServices(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)

	setupSvc := service.NewSetupService(env.userRepo, env.storageConfigRepo, env.hasher)
	authSvc := service.NewAuthService(env.userRepo, env.jwt, env.hasher)

	status, err := setupSvc.GetStatus(ctx)
	if err != nil || status.Initialized {
		t.Fatalf("expected uninitialized status, got %+v err=%v", status, err)
	}

	localPath := filepath.Join(t.TempDir(), "snaps")
	if err := setupSvc.Initialize(ctx, port.InitializeSystemCommand{
		AdminUsername: "admin",
		AdminPassword: "password123",
		StorageType:   domain.StorageTypeLocal,
		LocalPath:     &localPath,
	}); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}

	// Second initialize fails with SYSTEM_ALREADY_INITIALIZED
	err = setupSvc.Initialize(ctx, port.InitializeSystemCommand{
		AdminUsername: "admin2",
		AdminPassword: "password123",
		StorageType:   domain.StorageTypeLocal,
		LocalPath:     &localPath,
	})
	var domErr *domain.DomainError
	if !errors.As(err, &domErr) || domErr.Code != domain.ErrCodeSystemAlreadyInitialized {
		t.Fatalf("expected SYSTEM_ALREADY_INITIALIZED, got %v", err)
	}

	tok, err := authSvc.Login(ctx, port.LoginCommand{Username: "admin", Password: "password123"})
	if err != nil || tok.Token == "" {
		t.Fatalf("login failed: %v", err)
	}

	if _, err := authSvc.Login(ctx, port.LoginCommand{Username: "admin", Password: "wrong"}); !errors.As(err, &domErr) || domErr.Code != domain.ErrCodeInvalidCredentials {
		t.Fatalf("expected INVALID_CREDENTIALS, got %v", err)
	}

	if err := authSvc.ChangePassword(ctx, port.ChangePasswordCommand{
		Username:        "admin",
		CurrentPassword: "password123",
		NewPassword:     "newpass123",
	}); err != nil {
		t.Fatalf("change password failed: %v", err)
	}

	if _, err := authSvc.Login(ctx, port.LoginCommand{Username: "admin", Password: "newpass123"}); err != nil {
		t.Fatalf("login with new password failed: %v", err)
	}
}

func TestStorageSettingsServiceSecretPreservation(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	svc := service.NewStorageSettingsService(env.storageConfigRepo, env.storageMgr)

	bucket, region, ak, sk := "b1", "us-east-1", "access-key-1", "secret-key-1"
	saved, err := svc.Update(ctx, port.UpdateStorageSettingsCommand{
		StorageType: domain.StorageTypeS3,
		S3Bucket:    &bucket,
		S3Region:    &region,
		S3AccessKey: &ak,
		S3SecretKey: &sk,
	})
	if err != nil || *saved.S3AccessKey != "access-key-1" {
		t.Fatalf("s3 save failed: %+v err=%v", saved, err)
	}

	// Updating without secrets preserves existing keys
	blank := ""
	updated, err := svc.Update(ctx, port.UpdateStorageSettingsCommand{
		StorageType: domain.StorageTypeS3,
		S3Bucket:    &bucket,
		S3Region:    &region,
		S3AccessKey: &blank,
		S3SecretKey: nil,
	})
	if err != nil {
		t.Fatalf("s3 update failed: %v", err)
	}
	if *updated.S3AccessKey != "access-key-1" || *updated.S3SecretKey != "secret-key-1" {
		t.Fatalf("expected secrets preserved, got ak=%v sk=%v", updated.S3AccessKey, updated.S3SecretKey)
	}

	// SMB secret preservation when username+domain match
	host, share, smbUser, smbPass, smbDom := "nas.local", "snaps", "alice", "smb-pass", "CORP"
	_, err = svc.Update(ctx, port.UpdateStorageSettingsCommand{
		StorageType: domain.StorageTypeSMB,
		SMBHost:     &host,
		SMBShare:    &share,
		SMBUsername: &smbUser,
		SMBDomain:   &smbDom,
		SMBPassword: &smbPass,
	})
	if err != nil {
		t.Fatalf("smb save failed: %v", err)
	}

	updatedSMB, err := svc.Update(ctx, port.UpdateStorageSettingsCommand{
		StorageType: domain.StorageTypeSMB,
		SMBHost:     &host,
		SMBShare:    &share,
		SMBUsername: &smbUser,
		SMBDomain:   &smbDom,
		SMBPassword: nil,
	})
	if err != nil || updatedSMB.SMBPassword == nil || *updatedSMB.SMBPassword != "smb-pass" {
		t.Fatalf("expected SMB password preserved, got %+v err=%v", updatedSMB, err)
	}
}

func TestSnapshotQueryAndCompareServicesEndToEnd(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)

	// Configure local storage
	snapRoot := filepath.Join(t.TempDir(), "snaps")
	localCfg, _ := domain.NewLocalStorageConfig(snapRoot)
	_, _ = env.storageConfigRepo.Save(ctx, localCfg)
	env.storageMgr.Refresh()

	// Create source SQLite DB simulating a datasource
	srcDBPath := filepath.Join(t.TempDir(), "source.db")
	srcDB, err := sql.Open("sqlite", srcDBPath)
	if err != nil {
		t.Fatalf("open source db: %v", err)
	}
	defer srcDB.Close()

	_, err = srcDB.Exec(`
		CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, role TEXT);
		INSERT INTO users VALUES (1, 'Alice', 'admin'), (2, 'Bob', 'user');
	`)
	if err != nil {
		t.Fatalf("seed source db: %v", err)
	}

	dialect := &sqliteTestDialect{
		dbPath: srcDBPath,
		pks:    map[string][]string{"users": {"id"}},
	}
	registry := database.NewDialectRegistry(dialect)
	sched := &noopScheduler{}

	dsSvc := service.NewDatasourceService(env.dsRepo, env.enc, registry, sched)
	snapSvc := service.NewSnapshotService(env.dsRepo, env.snapRepo, env.storageMgr, registry, env.enc, env.parquetWriter)
	querySvc := service.NewQueryService(env.queryEngine, env.snapRepo, env.storageConfigRepo, env.storageMgr)
	compareSvc := service.NewCompareService(env.queryEngine, env.snapRepo, env.storageConfigRepo, env.storageMgr)

	ds, err := dsSvc.Register(ctx, port.RegisterDatasourceCommand{
		Name:            "demo-db",
		Type:            domain.DatabaseTypePostgreSQL,
		Host:            "localhost",
		Port:            5432,
		Database:        "sample",
		Username:        "demo",
		Password:        "secret",
		Schemas:         []string{"main"},
		RetentionPolicy: domain.RetentionPolicy{DailyMaxCount: 5},
	})
	if err != nil {
		t.Fatalf("register datasource: %v", err)
	}

	// Capture snapshot 1
	snap1, err := snapSvc.TakeSnapshot(ctx, ds.ID)
	if err != nil || snap1.Status != domain.SnapshotStatusCompleted || len(snap1.Tables) != 1 {
		t.Fatalf("snap1 failed: %+v err=%v", snap1, err)
	}

	// Mutate source DB: update Bob, remove Alice? No: update Bob's role, add Charlie, remove nothing (or remove Alice -> ADDED, REMOVED, CHANGED)
	_, err = srcDB.Exec(`
		DELETE FROM users WHERE id = 1;
		UPDATE users SET role = 'superadmin' WHERE id = 2;
		INSERT INTO users VALUES (3, 'Charlie', 'guest');
	`)
	if err != nil {
		t.Fatalf("mutate source db: %v", err)
	}

	// Capture snapshot 2
	snap2, err := snapSvc.TakeSnapshot(ctx, ds.ID)
	if err != nil || snap2.Status != domain.SnapshotStatusCompleted {
		t.Fatalf("snap2 failed: %+v err=%v", snap2, err)
	}

	// Query with single snapshot alias (supports both root view and aliased view)
	qRes, err := querySvc.ExecuteQuery(ctx, port.ExecuteQueryCommand{
		SQL:   "SELECT id, name FROM s1.users ORDER BY id",
		Limit: 10,
		Context: &port.SnapshotContext{
			Snapshots: []port.AliasedSnapshot{{SnapshotID: snap1.ID, Alias: "s1"}},
		},
	})
	if err != nil || len(qRes.Rows) != 2 {
		t.Fatalf("query with context failed: %+v err=%v", qRes, err)
	}

	// Duplicate or reserved alias must fail with BadRequestError
	_, err = querySvc.ExecuteQuery(ctx, port.ExecuteQueryCommand{
		SQL:   "SELECT 1",
		Limit: 10,
		Context: &port.SnapshotContext{
			Snapshots: []port.AliasedSnapshot{{SnapshotID: snap1.ID, Alias: "main"}},
		},
	})
	var badReq *domain.BadRequestError
	if !errors.As(err, &badReq) {
		t.Fatalf("expected BadRequestError for reserved alias, got %v", err)
	}

	// Compare unified diff (with PK)
	diffRes, err := compareSvc.CompareUnifiedDiff(ctx, port.CompareUnifiedDiffCommand{
		LeftSnapshotID:  snap1.ID,
		RightSnapshotID: snap2.ID,
		TableName:       "main.users",
		Limit:           50,
		Offset:          0,
	})
	if err != nil {
		t.Fatalf("unified diff failed: %v", err)
	}
	if diffRes.Summary.Added != 1 || diffRes.Summary.Removed != 1 || diffRes.Summary.Changed != 1 {
		t.Fatalf("unexpected diff summary: %+v", diffRes.Summary)
	}

	// Compare stats & schema
	stats, err := compareSvc.CompareStats(ctx, port.CompareStatsCommand{
		LeftSnapshotID:  snap1.ID,
		RightSnapshotID: snap2.ID,
		TableName:       "users",
	})
	if err != nil || stats.LeftRowCount != 2 || stats.RightRowCount != 2 {
		t.Fatalf("compare stats failed: %+v err=%v", stats, err)
	}

	schemaRes, err := compareSvc.CompareSchema(ctx, port.CompareSchemaCommand{
		LeftSnapshotID:  snap1.ID,
		RightSnapshotID: snap2.ID,
	})
	if err != nil || len(schemaRes.TablesUnchanged) != 1 {
		t.Fatalf("compare schema failed: %+v err=%v", schemaRes, err)
	}

	// Stale & startup recovery
	stale := domain.ReconstituteSnapshot(
		domain.NewSnapshotID(),
		ds.ID,
		ds.Name,
		domain.SnapshotTypeDaily,
		"2026-12-16",
		time.Now().UTC().Add(-1*time.Hour),
		domain.SnapshotStatusRunning,
		nil, nil, nil, nil, nil,
	)
	recent := domain.StartSnapshot(ds.ID, ds.Name, domain.SnapshotTypeDaily, "2026-12-17")
	_, _ = env.snapRepo.Save(ctx, stale)
	_, _ = env.snapRepo.Save(ctx, recent)

	nStale, err := snapSvc.RecoverStale(ctx)
	if err != nil || nStale != 1 {
		t.Fatalf("expected 1 stale recovered, got %d err=%v", nStale, err)
	}
	nAll, err := snapSvc.RecoverAll(ctx)
	if err != nil || nAll != 1 {
		t.Fatalf("expected 1 remaining orphan recovered, got %d err=%v", nAll, err)
	}

	// Retention pruning check
	_, err = dsSvc.Update(ctx, ds.ID, port.UpdateDatasourceCommand{
		Name:            ds.Name,
		Type:            ds.Type,
		Host:            ds.Host,
		Port:            ds.Port,
		Database:        ds.Database,
		Username:        ds.Username,
		Schemas:         ds.Schemas,
		RetentionPolicy: domain.RetentionPolicy{DailyMaxCount: 1},
	})
	if err != nil {
		t.Fatalf("update retention: %v", err)
	}
	snap3, err := snapSvc.TakeSnapshot(ctx, ds.ID)
	if err != nil || snap3.Status != domain.SnapshotStatusCompleted {
		t.Fatalf("snap3 failed: %+v err=%v", snap3, err)
	}
	remaining, _ := snapSvc.GetByDatasourceID(ctx, ds.ID)
	completedDaily := 0
	for _, s := range remaining {
		if s.Status == domain.SnapshotStatusCompleted && s.SnapshotType == domain.SnapshotTypeDaily {
			completedDaily++
		}
	}
	if completedDaily != 1 {
		t.Fatalf("expected retention to prune to 1 completed daily snapshot, got %d (total=%d)", completedDaily, len(remaining))
	}
	_ = fmt.Sprint()
}
