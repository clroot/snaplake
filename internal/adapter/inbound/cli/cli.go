package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// CLI handles snaplake command-line subcommands (server, snapshot, setup).
type CLI struct {
	takeSnapshotUseCase port.TakeSnapshotUseCase
	datasourceRepo      port.DatasourceRepository
	initSystemUseCase   port.InitializeSystemUseCase
	out                 io.Writer
}

// NewCLI creates a CLI handler.
func NewCLI(
	takeSnapshotUseCase port.TakeSnapshotUseCase,
	datasourceRepo port.DatasourceRepository,
	initSystemUseCase port.InitializeSystemUseCase,
	out io.Writer,
) *CLI {
	return &CLI{
		takeSnapshotUseCase: takeSnapshotUseCase,
		datasourceRepo:      datasourceRepo,
		initSystemUseCase:   initSystemUseCase,
		out:                 out,
	}
}

// Run inspects args. If handled is false, the caller should start the HTTP server.
func (c *CLI) Run(ctx context.Context, args []string) (handled bool, err error) {
	if len(args) == 0 {
		return false, nil
	}

	mode := args[0]
	switch mode {
	case "server":
		return false, nil
	case "snapshot":
		return true, c.runSnapshot(ctx, args[1:])
	case "setup":
		return true, c.runSetup(ctx, args[1:])
	default:
		if strings.HasPrefix(mode, "--") {
			return false, nil
		}
		c.printUsage()
		return true, nil
	}
}

func (c *CLI) runSnapshot(ctx context.Context, args []string) error {
	datasourceFilter := "all"
	if v, ok := findFlag(args, "--datasource="); ok {
		datasourceFilter = v
	}

	slog.Info("Running snapshot in CLI mode", "datasource", datasourceFilter)

	var datasources []*domain.Datasource
	if datasourceFilter == "all" {
		list, err := c.datasourceRepo.FindAllEnabled(ctx)
		if err != nil {
			return err
		}
		datasources = list
	} else {
		all, err := c.datasourceRepo.FindAll(ctx)
		if err != nil {
			return err
		}
		for _, ds := range all {
			if ds.Name == datasourceFilter {
				datasources = append(datasources, ds)
				break
			}
		}
		if len(datasources) == 0 {
			slog.Error("Datasource not found", "name", datasourceFilter)
			return fmt.Errorf("datasource '%s' not found", datasourceFilter)
		}
	}

	if len(datasources) == 0 {
		slog.Warn("No datasources found")
		return nil
	}

	for _, ds := range datasources {
		slog.Info("Taking snapshot for datasource", "name", ds.Name)
		snap, err := c.takeSnapshotUseCase.TakeSnapshot(ctx, ds.ID)
		if err != nil {
			slog.Error("Failed to take snapshot", "datasource", ds.Name, "error", err)
			continue
		}
		slog.Info("Snapshot completed",
			"snapshotId", snap.ID,
			"datasource", ds.Name,
			"tables", len(snap.Tables),
			"status", snap.Status,
		)
	}
	return nil
}

func (c *CLI) runSetup(ctx context.Context, args []string) error {
	username, hasUser := findFlag(args, "--username=")
	password, hasPass := findFlag(args, "--password=")
	storagePath, hasPath := findFlag(args, "--storage-path=")

	if !hasUser || !hasPass || username == "" || password == "" {
		msg := "Usage: snaplake setup --username=<admin> --password=<pass> [--storage-path=<path>]"
		slog.Error(msg)
		return fmt.Errorf("%s", msg)
	}

	localPath := "./data/snapshots"
	if hasPath && storagePath != "" {
		localPath = storagePath
	}

	err := c.initSystemUseCase.Initialize(ctx, port.InitializeSystemCommand{
		AdminUsername: username,
		AdminPassword: password,
		StorageType:   domain.StorageTypeLocal,
		LocalPath:     &localPath,
	})
	if err != nil {
		slog.Error("Setup failed", "error", err)
		return err
	}

	slog.Info("System initialized successfully", "adminUser", username)
	return nil
}

func (c *CLI) printUsage() {
	_, _ = fmt.Fprintln(c.out, `Usage: snaplake [command] [options]

Commands:
  server                          Start the web server (default)
  snapshot [--datasource=<name>]   Take a snapshot (all or specific datasource)
  setup --username=<admin> --password=<pass> [--storage-path=<path>]
                                  Initialize the system`)
}

func findFlag(args []string, prefix string) (string, bool) {
	for _, a := range args {
		if strings.HasPrefix(a, prefix) {
			return strings.TrimPrefix(a, prefix), true
		}
	}
	return "", false
}
