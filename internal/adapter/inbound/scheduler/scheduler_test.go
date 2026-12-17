package scheduler_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clroot/snaplake/internal/adapter/inbound/scheduler"
	"github.com/clroot/snaplake/internal/domain"
)

type stubTakeSnapshot struct {
	calls atomic.Int32
}

func (s *stubTakeSnapshot) TakeSnapshot(_ context.Context, dsID domain.DatasourceID) (*domain.SnapshotMeta, error) {
	s.calls.Add(1)
	snap := domain.StartSnapshot(dsID, "ds", domain.SnapshotTypeDaily, "2026-12-17")
	_ = snap.Complete()
	return snap, nil
}

type stubDatasourceRepo struct {
	items []*domain.Datasource
}

func (r *stubDatasourceRepo) Save(_ context.Context, ds *domain.Datasource) (*domain.Datasource, error) {
	return ds, nil
}
func (r *stubDatasourceRepo) DeleteByID(_ context.Context, _ domain.DatasourceID) error { return nil }
func (r *stubDatasourceRepo) FindByID(_ context.Context, _ domain.DatasourceID) (*domain.Datasource, error) {
	return nil, nil
}
func (r *stubDatasourceRepo) FindAll(_ context.Context) ([]*domain.Datasource, error) { return r.items, nil }
func (r *stubDatasourceRepo) FindAllEnabled(_ context.Context) ([]*domain.Datasource, error) {
	return r.items, nil
}

type stubRecoveryUseCase struct {
	recoverAllCount   int
	recoverStaleCount int
}

func (s *stubRecoveryUseCase) RecoverAll(_ context.Context) (int, error)   { return s.recoverAllCount, nil }
func (s *stubRecoveryUseCase) RecoverStale(_ context.Context) (int, error) { return s.recoverStaleCount, nil }

func TestSnapshotSchedulerLifecycle(t *testing.T) {
	cron5 := "0 2 * * *"
	ds, err := domain.NewDatasource(
		"ds1",
		domain.DatabaseTypePostgreSQL,
		"localhost",
		5432,
		"db",
		"user",
		"pw",
		[]string{"public"},
		&cron5,
		domain.RetentionPolicy{},
		nil,
	)
	if err != nil {
		t.Fatalf("new ds: %v", err)
	}

	take := &stubTakeSnapshot{}
	repo := &stubDatasourceRepo{items: []*domain.Datasource{ds}}
	sched := scheduler.NewSnapshotScheduler(take, repo)

	if err := sched.Initialize(context.Background()); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	sched.Start()
	defer sched.Stop()

	list := sched.ListScheduled()
	if len(list) != 1 || list[0].DatasourceID != ds.ID {
		t.Fatalf("expected 1 scheduled datasource, got %+v", list)
	}

	// Reschedule disabled -> unregisters
	ds.Disable()
	sched.Reschedule(ds)
	if len(sched.ListScheduled()) != 0 {
		t.Fatalf("expected 0 scheduled tasks after disable")
	}

	// Test 6-field every-second cron execution
	ds.Enable()
	everySec := "*/1 * * * * *"
	ds.CronExpression = &everySec
	sched.Reschedule(ds)

	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if take.calls.Load() > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if take.calls.Load() == 0 {
		t.Fatal("expected cron job to trigger at least once")
	}
}

func TestSnapshotRecovery(t *testing.T) {
	uc := &stubRecoveryUseCase{recoverAllCount: 2, recoverStaleCount: 1}
	rec := scheduler.NewSnapshotRecovery(uc)
	rec.RecoverOnStartup(context.Background())
	rec.RecoverStaleOnce(context.Background())
}
