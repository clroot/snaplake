package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
)

const defaultRecoveryInterval = 5 * time.Minute

// SnapshotRecovery handles startup orphan recovery and periodic stale RUNNING snapshot recovery.
type SnapshotRecovery struct {
	useCase  port.RecoverOrphanedSnapshotsUseCase
	interval time.Duration
}

// NewSnapshotRecovery creates a SnapshotRecovery with a 5-minute scan interval.
func NewSnapshotRecovery(useCase port.RecoverOrphanedSnapshotsUseCase) *SnapshotRecovery {
	return &SnapshotRecovery{
		useCase:  useCase,
		interval: defaultRecoveryInterval,
	}
}

// RecoverOnStartup marks any RUNNING snapshots left over from a prior run as FAILED.
func (r *SnapshotRecovery) RecoverOnStartup(ctx context.Context) {
	count, err := r.useCase.RecoverAll(ctx)
	if err != nil {
		slog.Error("Failed to recover orphaned snapshots on startup", "error", err)
		return
	}
	if count > 0 {
		slog.Warn("Recovered orphaned RUNNING snapshot(s) on startup", "count", count)
	}
}

// RecoverStaleOnce runs a single stale snapshot scan.
func (r *SnapshotRecovery) RecoverStaleOnce(ctx context.Context) {
	count, err := r.useCase.RecoverStale(ctx)
	if err != nil {
		slog.Error("Failed to recover stale snapshots", "error", err)
		return
	}
	if count > 0 {
		slog.Warn("Recovered stale RUNNING snapshot(s)", "count", count)
	}
}

// StartStaleRecovery launches a background ticker that periodically recovers stale RUNNING snapshots until ctx is cancelled.
func (r *SnapshotRecovery) StartStaleRecovery(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.RecoverStaleOnce(ctx)
			}
		}
	}()
}
