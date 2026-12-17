package domain_test

import (
	"testing"

	"github.com/clroot/snaplake/internal/domain"
)

func TestDatasourceValidation(t *testing.T) {
	policy, err := domain.NewRetentionPolicy(7, 12)
	if err != nil {
		t.Fatalf("unexpected retention policy error: %v", err)
	}

	ds, err := domain.NewDatasource(
		"prod-pg",
		domain.DatabaseTypePostgreSQL,
		"localhost",
		5432,
		"appdb",
		"reader",
		"enc-pw",
		[]string{"public"},
		nil,
		policy,
		nil,
	)
	if err != nil {
		t.Fatalf("expected valid datasource, got error: %v", err)
	}
	if !ds.Enabled {
		t.Fatal("expected new datasource to be enabled")
	}
	ds.Disable()
	if ds.Enabled {
		t.Fatal("expected datasource to be disabled")
	}
	ds.Enable()
	if !ds.Enabled {
		t.Fatal("expected datasource to be enabled")
	}

	badNames := []string{"", "   ", "../evil", "a/b", `a\b`}
	for _, name := range badNames {
		if _, err := domain.NewDatasource(name, domain.DatabaseTypePostgreSQL, "localhost", 5432, "db", "u", "p", []string{"public"}, nil, policy, nil); err == nil {
			t.Errorf("expected error for invalid datasource name %q", name)
		}
	}

	if _, err := domain.NewDatasource("ok", domain.DatabaseTypePostgreSQL, "localhost", 0, "db", "u", "p", []string{"public"}, nil, policy, nil); err == nil {
		t.Error("expected error for port 0")
	}
	if _, err := domain.NewDatasource("ok", domain.DatabaseTypePostgreSQL, "localhost", 65536, "db", "u", "p", []string{"public"}, nil, policy, nil); err == nil {
		t.Error("expected error for port 65536")
	}
	if _, err := domain.NewDatasource("ok", domain.DatabaseTypePostgreSQL, "localhost", 5432, "db", "u", "p", []string{}, nil, policy, nil); err == nil {
		t.Error("expected error for empty schemas")
	}
	if _, err := domain.NewRetentionPolicy(-1, 0); err == nil {
		t.Error("expected error for negative dailyMaxCount")
	}
}

func TestSnapshotMetaStateMachine(t *testing.T) {
	snap := domain.StartSnapshot(domain.NewDatasourceID(), "ds1", domain.SnapshotTypeDaily, "2026-12-17")
	if snap.Status != domain.SnapshotStatusRunning {
		t.Fatalf("expected RUNNING, got %s", snap.Status)
	}

	if err := snap.AddTable(domain.TableMeta{Schema: "public", Table: "users", RowCount: 10, SizeBytes: 100, StoragePath: "p.parquet"}); err != nil {
		t.Fatalf("add table failed: %v", err)
	}
	if err := snap.Complete(); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	if snap.Status != domain.SnapshotStatusCompleted || snap.CompletedAt == nil {
		t.Fatal("expected COMPLETED with non-nil CompletedAt")
	}

	if err := snap.AddTable(domain.TableMeta{Schema: "public", Table: "x"}); err == nil {
		t.Error("expected error adding table after completion")
	}
	if err := snap.Fail("late fail"); err == nil {
		t.Error("expected error failing completed snapshot")
	}
}

func TestStorageConfigSMBValidation(t *testing.T) {
	port := 445
	path := "  snaplake/sub  "
	domainName := "  CORP "
	username := " svc "
	password := "secret"

	cfg, err := domain.NewSMBStorageConfig(" nas.local ", " snapshots ", &port, &path, &domainName, &username, &password)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if *cfg.SMBHost != "nas.local" || *cfg.SMBShare != "snapshots" || *cfg.SMBPath != "snaplake/sub" || *cfg.SMBDomain != "CORP" || *cfg.SMBUsername != "svc" || *cfg.SMBPassword != "secret" {
		t.Fatalf("unexpected normalized SMB config: %+v", cfg)
	}

	// Empty username clears password
	blankUser := "   "
	cfg2, err := domain.NewSMBStorageConfig("nas.local", "snapshots", nil, nil, nil, &blankUser, &password)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg2.SMBUsername != nil || cfg2.SMBPassword != nil {
		t.Fatal("expected nil username and password when username is blank")
	}

	// Path traversal blocked
	traversal := "a/../b"
	if _, err := domain.NewSMBStorageConfig("nas.local", "snapshots", nil, &traversal, nil, nil, nil); err == nil {
		t.Error("expected path traversal error for SMB path")
	}

	// Share with separator blocked
	if _, err := domain.NewSMBStorageConfig("nas.local", "bad/share", nil, nil, nil, nil, nil); err == nil {
		t.Error("expected error for SMB share containing slash")
	}
}
