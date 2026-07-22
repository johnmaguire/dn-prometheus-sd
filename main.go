// Command dn-prometheus-sd generates Prometheus file_sd target files from
// Defined Networking (Managed Nebula) host tags.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/johnmaguire/dn-prometheus-sd/internal/config"
	"github.com/johnmaguire/dn-prometheus-sd/internal/dnapi"
	"github.com/johnmaguire/dn-prometheus-sd/internal/filesd"
)

// version is set at build time via -ldflags "-X main.version=...". For
// go-installed binaries it falls back to the module version from build info.
var version = "dev"

func buildVersion() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

type options struct {
	configPath string
	tokenFile  string
	interval   time.Duration
	dryRun     bool
	emptyGuard bool
	logLevel   string
}

func main() {
	var opts options
	var showVersion bool
	flag.StringVar(&opts.configPath, "config", "", "path to YAML config file (required)")
	flag.StringVar(&opts.tokenFile, "token-file", "", "file containing the API token (default: DN_API_TOKEN env var)")
	flag.DurationVar(&opts.interval, "interval", 0, "run continuously, refreshing at this interval (default: run once and exit)")
	flag.BoolVar(&opts.dryRun, "dry-run", false, "print would-be file contents and diffs without writing")
	flag.BoolVar(&opts.emptyGuard, "empty-guard", true, "refuse to act when the API returns zero hosts but existing target files are non-empty")
	flag.StringVar(&opts.logLevel, "log-level", "info", "log level: debug, info, warn, error")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Parse()

	if showVersion {
		fmt.Println("dn-prometheus-sd", buildVersion())
		return
	}

	logger, err := newLogger(opts.logLevel)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if opts.configPath == "" {
		fmt.Fprintln(os.Stderr, "-config is required")
		flag.Usage()
		os.Exit(2)
	}

	if err := run(opts, logger); err != nil {
		logger.Error("run failed", "error", err)
		os.Exit(1)
	}
}

func newLogger(level string) (*slog.Logger, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid -log-level %q: %w", level, err)
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l})), nil
}

func run(opts options, logger *slog.Logger) error {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		return err
	}
	token, err := loadToken(opts.tokenFile)
	if err != nil {
		return err
	}
	client := dnapi.NewClient(token)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if opts.interval <= 0 {
		return runOnce(ctx, client, cfg, opts, logger)
	}

	logger.Info("starting daemon", "interval", opts.interval, "version", version)
	ticker := time.NewTicker(opts.interval)
	defer ticker.Stop()
	for {
		if err := runOnce(ctx, client, cfg, opts, logger); err != nil {
			if ctx.Err() != nil {
				logger.Info("shutting down")
				return nil
			}
			logger.Error("refresh failed; keeping existing target files", "error", err)
		}
		select {
		case <-ctx.Done():
			logger.Info("shutting down")
			return nil
		case <-ticker.C:
		}
	}
}

func runOnce(ctx context.Context, client *dnapi.Client, cfg *config.Config, opts options, logger *slog.Logger) error {
	hosts, err := client.ListHosts(ctx)
	if err != nil {
		return err
	}
	logger.Debug("fetched hosts", "count", len(hosts))

	if len(hosts) == 0 && opts.emptyGuard && haveExistingTargets(cfg, logger) {
		return fmt.Errorf("API returned zero hosts but existing target files are non-empty; refusing to act (disable with -empty-guard=false)")
	}

	jobs := filesd.Build(hosts, cfg, logger)

	names := make([]string, 0, len(jobs))
	for job := range jobs {
		names = append(names, job)
	}
	sort.Strings(names)

	for _, job := range names {
		data, err := filesd.Marshal(jobs[job])
		if err != nil {
			return fmt.Errorf("marshaling job %s: %w", job, err)
		}
		path := filepath.Join(cfg.OutputDir, job+".json")

		if opts.dryRun {
			printDryRun(path, data)
			continue
		}
		changed, err := filesd.WriteFile(path, data)
		if err != nil {
			return fmt.Errorf("writing job %s: %w", job, err)
		}
		logger.Info("wrote targets", "job", job, "file", path,
			"targets", len(jobs[job]), "changed", changed)
	}

	if opts.dryRun {
		return nil
	}
	removed, err := filesd.CleanupStale(cfg.OutputDir, cfg.Jobs())
	if err != nil {
		return err
	}
	for _, name := range removed {
		logger.Info("removed stale target file", "file", filepath.Join(cfg.OutputDir, name))
	}
	return nil
}

// haveExistingTargets reports whether any configured job's output file
// currently contains targets. Used by the empty-list guard: an API that
// suddenly reports zero hosts is more likely broken than a network that
// suddenly lost every host.
func haveExistingTargets(cfg *config.Config, logger *slog.Logger) bool {
	for job := range cfg.Jobs() {
		data, err := os.ReadFile(filepath.Join(cfg.OutputDir, job+".json"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(data)) != "[]" {
			logger.Debug("existing non-empty target file", "job", job)
			return true
		}
	}
	return false
}

func printDryRun(path string, data []byte) {
	fmt.Printf("--- %s ---\n%s", path, data)
	existing, err := os.ReadFile(path)
	if err != nil {
		existing = nil
	}
	if diff := filesd.Diff(existing, data); diff != "" {
		fmt.Printf("--- diff for %s ---\n%s", path, diff)
	} else {
		fmt.Printf("--- %s unchanged ---\n", path)
	}
	fmt.Println()
}

func loadToken(tokenFile string) (string, error) {
	if tokenFile != "" {
		data, err := os.ReadFile(tokenFile)
		if err != nil {
			return "", fmt.Errorf("reading token file: %w", err)
		}
		token := strings.TrimSpace(string(data))
		if token == "" {
			return "", fmt.Errorf("token file %s is empty", tokenFile)
		}
		return token, nil
	}
	if token := os.Getenv("DN_API_TOKEN"); token != "" {
		return token, nil
	}
	return "", fmt.Errorf("no API token: set DN_API_TOKEN or pass -token-file")
}
