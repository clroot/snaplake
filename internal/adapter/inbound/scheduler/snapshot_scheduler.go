package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
	"github.com/robfig/cron/v3"
)

type scheduledEntry struct {
	entryID        cron.EntryID
	datasourceName string
	cronExpression string
}

// SnapshotScheduler manages cron-based scheduled snapshots using robfig/cron.
type SnapshotScheduler struct {
	cron           *cron.Cron
	takeUseCase    port.TakeSnapshotUseCase
	datasourceRepo port.DatasourceRepository

	mu      sync.Mutex
	entries map[domain.DatasourceID]scheduledEntry
	ctx     context.Context
	cancel  context.CancelFunc
}

// NewSnapshotScheduler creates a SnapshotScheduler.
func NewSnapshotScheduler(
	takeUseCase port.TakeSnapshotUseCase,
	datasourceRepo port.DatasourceRepository,
) *SnapshotScheduler {
	ctx, cancel := context.WithCancel(context.Background())
	return &SnapshotScheduler{
		cron:           cron.New(cron.WithSeconds()),
		takeUseCase:    takeUseCase,
		datasourceRepo: datasourceRepo,
		entries:        make(map[domain.DatasourceID]scheduledEntry),
		ctx:            ctx,
		cancel:         cancel,
	}
}

// Initialize registers all enabled datasources that have a cron expression.
func (s *SnapshotScheduler) Initialize(ctx context.Context) error {
	enabled, err := s.datasourceRepo.FindAllEnabled(ctx)
	if err != nil {
		return err
	}
	for _, ds := range enabled {
		if ds.CronExpression != nil && strings.TrimSpace(*ds.CronExpression) != "" {
			s.Register(ds)
		}
	}
	s.mu.Lock()
	count := len(s.entries)
	s.mu.Unlock()
	slog.Info("Initialized scheduled snapshot tasks", "count", count)
	return nil
}

// Start begins executing scheduled cron jobs.
func (s *SnapshotScheduler) Start() {
	s.cron.Start()
}

// Stop halts scheduled cron jobs and waits for running jobs to finish.
func (s *SnapshotScheduler) Stop() {
	s.cancel()
	ctx := s.cron.Stop()
	<-ctx.Done()
}

// Register schedules snapshots for ds if it has a cron expression.
func (s *SnapshotScheduler) Register(ds *domain.Datasource) {
	if ds.CronExpression == nil || strings.TrimSpace(*ds.CronExpression) == "" {
		return
	}
	cronExpr := *ds.CronExpression

	s.Unregister(ds.ID)

	spec := toSixFieldCron(cronExpr)
	dsID := ds.ID
	dsName := ds.Name

	entryID, err := s.cron.AddFunc(spec, func() {
		s.executeSnapshot(dsID, dsName)
	})
	if err != nil {
		slog.Error("Invalid cron expression for datasource", "cron", cronExpr, "datasource", dsName, "error", err)
		return
	}

	s.mu.Lock()
	s.entries[ds.ID] = scheduledEntry{
		entryID:        entryID,
		datasourceName: ds.Name,
		cronExpression: cronExpr,
	}
	s.mu.Unlock()

	slog.Info("Scheduled snapshot for datasource", "datasource", ds.Name, "cron", cronExpr)
}

// Unregister cancels any active schedule for datasourceID.
func (s *SnapshotScheduler) Unregister(datasourceID domain.DatasourceID) {
	s.mu.Lock()
	entry, ok := s.entries[datasourceID]
	if ok {
		delete(s.entries, datasourceID)
	}
	s.mu.Unlock()

	if ok {
		s.cron.Remove(entry.entryID)
		slog.Info("Unregistered scheduled snapshot for datasource", "datasource", entry.datasourceName)
	}
}

// Reschedule unregisters any old schedule and re-registers if enabled with a cron expression.
func (s *SnapshotScheduler) Reschedule(ds *domain.Datasource) {
	s.Unregister(ds.ID)
	if ds.CronExpression != nil && strings.TrimSpace(*ds.CronExpression) != "" && ds.Enabled {
		s.Register(ds)
	}
}

// ListScheduled returns metadata for all currently scheduled datasources.
func (s *SnapshotScheduler) ListScheduled() []port.ScheduledTaskInfo {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make([]port.ScheduledTaskInfo, 0, len(s.entries))
	for id, entry := range s.entries {
		var nextPtr *port.ScheduledTaskInfo
		_ = nextPtr
		e := s.cron.Entry(entry.entryID)
		info := port.ScheduledTaskInfo{
			DatasourceID:   id,
			DatasourceName: entry.datasourceName,
			CronExpression: entry.cronExpression,
		}
		if !e.Next.IsZero() {
			t := e.Next
			info.NextExecutionTime = &t
		}
		result = append(result, info)
	}
	return result
}

func (s *SnapshotScheduler) executeSnapshot(dsID domain.DatasourceID, dsName string) {
	slog.Info("Starting scheduled snapshot", "datasource", dsName)
	snap, err := s.takeUseCase.TakeSnapshot(s.ctx, dsID)
	if err != nil {
		var domainErr *domain.DomainError
		if errors.As(err, &domainErr) && domainErr.Code == domain.ErrCodeSnapshotAlreadyRunning {
			slog.Warn("event=scheduled_snapshot_skipped",
				"datasourceId", dsID,
				"datasourceName", dsName,
				"reason", err.Error(),
			)
			return
		}
		slog.Error("event=scheduled_snapshot_failed",
			"datasourceId", dsID,
			"datasourceName", dsName,
			"error", err,
		)
		return
	}

	if snap.Status == domain.SnapshotStatusCompleted {
		slog.Info("Completed scheduled snapshot", "datasource", dsName)
		return
	}
	slog.Error("event=scheduled_snapshot_failed",
		"datasourceId", dsID,
		"datasourceName", dsName,
		"snapshotId", snap.ID,
		"status", snap.Status,
		"reason", snap.ErrorMessage,
	)
}

func toSixFieldCron(expr string) string {
	fields := strings.Fields(expr)
	if len(fields) == 5 {
		return "0 " + strings.Join(fields, " ")
	}
	return strings.TrimSpace(expr)
}
