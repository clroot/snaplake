package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/clroot/snaplake/internal/adapter/inbound/scheduler"
	"github.com/clroot/snaplake/internal/adapter/inbound/web"
	"github.com/clroot/snaplake/internal/adapter/outbound/crypto"
	"github.com/clroot/snaplake/internal/adapter/outbound/database"
	"github.com/clroot/snaplake/internal/adapter/outbound/persistence"
	"github.com/clroot/snaplake/internal/adapter/outbound/query"
	"github.com/clroot/snaplake/internal/adapter/outbound/storage"
	"github.com/clroot/snaplake/internal/application/service"
)

func setupTestHTTPHandler(t *testing.T) http.Handler {
	t.Helper()
	dataDir := t.TempDir()

	db, err := persistence.OpenSQLite(dataDir)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	aesEnc, _ := crypto.NewAESEncryption("test-encryption-key-123456", "dev")
	hasher := crypto.NewArgon2Hasher()
	jwtProvider, _ := crypto.NewJWTProvider("test-jwt-secret-key-for-web-tests", 24)

	userRepo := persistence.NewUserRepo(db)
	dsRepo := persistence.NewDatasourceRepo(db)
	scRepo := persistence.NewStorageConfigRepo(db, aesEnc)
	snapRepo := persistence.NewSnapshotRepo(db)

	storageMgr := storage.NewStorageManager(scRepo, dataDir)
	dialectReg := database.NewDialectRegistry(database.NewPostgresDialect(), database.NewMySQLDialect())
	parquetWriter := database.NewDuckDBParquetWriter()
	queryEngine := query.NewDuckDBQueryEngine()

	authSvc := service.NewAuthService(userRepo, jwtProvider, hasher)
	setupSvc := service.NewSetupService(userRepo, scRepo, hasher)
	snapSvc := service.NewSnapshotService(dsRepo, snapRepo, storageMgr, dialectReg, aesEnc, parquetWriter)
	sched := scheduler.NewSnapshotScheduler(snapSvc, dsRepo)
	dsSvc := service.NewDatasourceService(dsRepo, aesEnc, dialectReg, sched)
	querySvc := service.NewQueryService(queryEngine, snapRepo, scRepo, storageMgr)
	compareSvc := service.NewCompareService(queryEngine, snapRepo, scRepo, storageMgr)
	storageSvc := service.NewStorageSettingsService(scRepo, storageMgr)

	fakeStatic := fstest.MapFS{
		"index.html":        &fstest.MapFile{Data: []byte("<html><body>Snaplake SPA</body></html>")},
		"assets/app.js":     &fstest.MapFile{Data: []byte("console.log('ok');")},
	}

	return web.NewRouter(web.RouterDeps{
		TokenProvider:     jwtProvider,
		UserRepo:          userRepo,
		HealthHandler:     web.NewHealthHandler(db),
		SetupHandler:      web.NewSetupHandler(setupSvc, setupSvc, storageMgr),
		AuthHandler:       web.NewAuthHandler(authSvc, authSvc),
		DatasourceHandler: web.NewDatasourceHandler(dsSvc, dsSvc, dsSvc, dsSvc, dsSvc, dsSvc),
		SnapshotHandler:   web.NewSnapshotHandler(snapSvc, snapSvc, snapSvc, snapSvc),
		QueryHandler:      web.NewQueryHandler(querySvc, querySvc, querySvc),
		CompareHandler:    web.NewCompareHandler(compareSvc, compareSvc, compareSvc, compareSvc, compareSvc),
		StorageHandler:    web.NewStorageHandler(storageSvc, storageSvc, storageSvc, storageMgr),
		SPAHandler:        web.NewSPAHandlerWithFS(fakeStatic),
	})
}

func doReq(handler http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestWebEndToEndAPIContract(t *testing.T) {
	h := setupTestHTTPHandler(t)

	// 1. Health & SPA fallback
	res := doReq(h, "GET", "/health", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"UP"`) {
		t.Fatalf("GET /health failed: %d %s", res.Code, res.Body.String())
	}

	res = doReq(h, "GET", "/health/ready", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"NOT_CHECKED"`) {
		t.Fatalf("GET /health/ready failed: %d %s", res.Code, res.Body.String())
	}

	res = doReq(h, "GET", "/datasources/some-spa-route", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Snaplake SPA") {
		t.Fatalf("SPA fallback failed: %d %s", res.Code, res.Body.String())
	}

	res = doReq(h, "GET", "/assets/app.js", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "console.log") {
		t.Fatalf("static asset failed: %d %s", res.Code, res.Body.String())
	}

	// 2. Unauthenticated protected route -> 401
	res = doReq(h, "GET", "/api/datasources", nil, "")
	if res.Code != http.StatusUnauthorized || !strings.Contains(res.Body.String(), `"UNAUTHORIZED"`) {
		t.Fatalf("expected 401 UNAUTHORIZED, got %d %s", res.Code, res.Body.String())
	}

	// 3. Setup status & pre-init test-storage SMB custom port rejection
	res = doReq(h, "GET", "/api/setup/status", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"initialized":false`) {
		t.Fatalf("GET /api/setup/status failed: %d %s", res.Code, res.Body.String())
	}

	res = doReq(h, "POST", "/api/setup/test-storage", map[string]any{
		"storageType": "SMB",
		"smbHost":     "nas.local",
		"smbPort":     1445,
		"smbShare":    "snapshots",
	}, "")
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"BAD_REQUEST"`) {
		t.Fatalf("expected 400 BAD_REQUEST for custom SMB port, got %d %s", res.Code, res.Body.String())
	}

	// 4. Initialize system
	snapPath := filepath.Join(t.TempDir(), "snapshots")
	res = doReq(h, "POST", "/api/setup/initialize", map[string]any{
		"adminUsername": "admin",
		"adminPassword": "password123",
		"storageType":   "LOCAL",
		"localPath":     snapPath,
	}, "")
	if res.Code != http.StatusOK {
		t.Fatalf("initialize failed: %d %s", res.Code, res.Body.String())
	}

	// Post-init test-storage rejected
	res = doReq(h, "POST", "/api/setup/test-storage", map[string]any{
		"storageType": "LOCAL",
		"localPath":     snapPath,
	}, "")
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"BAD_REQUEST"`) {
		t.Fatalf("expected 400 post-init test-storage, got %d %s", res.Code, res.Body.String())
	}

	// 5. Login
	res = doReq(h, "POST", "/api/auth/login", map[string]any{
		"username": "admin",
		"password": "password123",
	}, "")
	if res.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", res.Code, res.Body.String())
	}
	var loginResp web.LoginResponse
	_ = json.Unmarshal(res.Body.Bytes(), &loginResp)
	token := loginResp.Token
	if token == "" {
		t.Fatal("expected non-empty JWT token")
	}

	// 6. Datasource CRUD & Validation
	res = doReq(h, "POST", "/api/datasources", map[string]any{
		"name":             "pg1",
		"type":             "POSTGRESQL",
		"host":             "localhost",
		"port":             5432,
		"database":         "app",
		"username":         "user",
		"password":         "pass",
		"schemas":          []string{"public"},
		"retentionDaily":   3,
		"retentionMonthly": 1,
	}, token)
	if res.Code != http.StatusCreated {
		t.Fatalf("create datasource failed: %d %s", res.Code, res.Body.String())
	}
	var dsResp web.DatasourceResponse
	_ = json.Unmarshal(res.Body.Bytes(), &dsResp)

	res = doReq(h, "GET", "/api/datasources/"+dsResp.ID, nil, token)
	if res.Code != http.StatusOK {
		t.Fatalf("get datasource failed: %d %s", res.Code, res.Body.String())
	}

	// Validation error on limit=0 in /api/query
	res = doReq(h, "POST", "/api/query", map[string]any{
		"sql":   "SELECT 1",
		"limit": 0,
	}, token)
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), `"VALIDATION_ERROR"`) {
		t.Fatalf("expected 400 VALIDATION_ERROR for limit=0, got %d %s", res.Code, res.Body.String())
	}

	// Valid /api/query
	res = doReq(h, "POST", "/api/query", map[string]any{
		"sql": "SELECT 42 AS answer",
	}, token)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"totalRows":1`) {
		t.Fatalf("valid query failed: %d %s", res.Code, res.Body.String())
	}

	// Storage settings GET & PUT masking
	res = doReq(h, "PUT", "/api/storage", map[string]any{
		"storageType": "S3",
		"s3Bucket":    "my-bucket",
		"s3Region":    "ap-northeast-2",
		"s3AccessKey": "AKIA12345678",
		"s3SecretKey": "SECRETKEY1234",
	}, token)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"AK********78"`) {
		t.Fatalf("put storage failed or secret not masked: %d %s", res.Code, res.Body.String())
	}

	res = doReq(h, "GET", "/api/storage/cache", nil, token)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"enabled":true`) {
		t.Fatalf("get cache status failed: %d %s", res.Code, res.Body.String())
	}

	// Missing datasource -> 404
	res = doReq(h, "GET", "/api/datasources/does-not-exist", nil, token)
	if res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), `"DATASOURCE_NOT_FOUND"`) {
		t.Fatalf("expected 404 DATASOURCE_NOT_FOUND, got %d %s", res.Code, res.Body.String())
	}

	// Unknown /api route returns 404, not SPA index.html
	res = doReq(h, "GET", "/api/nonexistent", nil, token)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /api route, got %d", res.Code)
	}

	// Delete datasource -> 204
	res = doReq(h, "DELETE", "/api/datasources/"+dsResp.ID, nil, token)
	if res.Code != http.StatusNoContent {
		t.Fatalf("expected 204 delete, got %d", res.Code)
	}
}
