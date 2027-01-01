package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"butterfly.orx.me/core"
	"butterfly.orx.me/core/app"

	butterapp "go.orx.me/apps/butter/internal/app"
	appconfig "go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/runtime/daemon"
)

const serviceName = "butter"

var h2cAddr = ":8081"

func main() {
	cfg := new(appconfig.AppConfig)
	daemonRegistry := daemon.NewRegistry()
	router, handlers := butterapp.SetupRoutes(cfg, daemonRegistry)

	channelCtx, channelCancel := context.WithCancel(context.Background())

	var bootstrapResult *butterapp.BootstrapResult

	teardown := sync.OnceValue(func() error {
		channelCancel()
		// Let calls through the MCP Gateway end, and stop the Detached AG-UI
		// runs, while the stores are still open. The wait is bounded, so that
		// nothing blocks process exit; a run still QUEUED or RUNNING
		// afterwards is failed as stale once this process's liveness lapses
		// (without Redis, at next startup).
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := handlers.Drain(shutdownCtx); err != nil {
			slog.Warn("calls and runs in flight did not end in time", "err", err)
		}
		if err := handlers.ShutdownWorkStation(shutdownCtx); err != nil {
			slog.Warn("work station shutdown incomplete", "err", err)
		}
		if bootstrapResult != nil {
			if err := bootstrapResult.Close(shutdownCtx); err != nil {
				return err
			}
		}
		return nil
	})

	svc := core.New(&app.Config{
		Namespace: "ai",
		Service:   serviceName,
		Config:    cfg,
		Router:    router,
		InitFunc: []func() error{
			func() error {
				if err := handlers.SeedConfig(channelCtx, cfg); err != nil {
					return err
				}
				var err error
				bootstrapResult, err = butterapp.StartChannels(channelCtx, cfg, handlers.AgentRepo(), handlers.ChannelRepo(), handlers.NotifyGroupRepo(), daemonRegistry, handlers.AutomationService())
				if err != nil {
					return err
				}
				handlers.Wire(bootstrapResult)

				return nil
			},
			func() error {
				_, err := butterapp.StartH2CServer(h2cAddr, router)
				return err
			},
		},
		TeardownFunc: []func() error{teardown},
	})

	// On SIGTERM or SIGINT, Butterfly's App.Run first waits for every request on
	// its own port, such as long streams, and runs the teardown after that. So it
	// also runs here at once, and only once, and then the process exits.
	signals, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	go exitAfterTeardown(signals, stopSignals, teardown, os.Exit)

	slog.Info("starting butterfly service", "service", serviceName, "commit", serverBuildCommit())
	svc.Run()
}

// exitAfterTeardown waits for ctx to end — the first SIGTERM or SIGINT in
// main — then runs teardown and exits. stopSignals hands signals back to
// their default handling first, so a second signal ends the process at once
// even while the teardown runs.
func exitAfterTeardown(ctx context.Context, stopSignals func(), teardown func() error, exit func(int)) {
	<-ctx.Done()
	stopSignals()
	slog.Info("shutting down: ending in-flight runs before exit")
	if err := teardown(); err != nil {
		slog.Warn("teardown failed", "err", err)
	}
	exit(0)
}
