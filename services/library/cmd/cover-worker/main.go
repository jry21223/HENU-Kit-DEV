package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"henukit.dev/library/internal/coverworker"
)

func main() {
	once := flag.Bool("once", false, "process at most one claimable cover task with periodic heartbeats, then exit")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := coverworker.LoadConfigFromEnv()
	if err != nil {
		logger.Error("invalid cover worker configuration", "error", err.Error())
		os.Exit(1)
	}
	renderer := coverworker.NewPopplerWebPRenderer()
	client := coverworker.NewClient(cfg, nil, nil, nil)
	worker, err := coverworker.NewWorker(cfg, client, renderer, logger)
	if err != nil {
		logger.Error("failed to initialize cover worker", "error", err.Error())
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *once {
		if err := renderer.CheckTools(ctx); err != nil {
			logger.Error("renderer preflight failed", "error", err.Error())
			os.Exit(1)
		}
		if err := client.SendHeartbeat(ctx, 0); err != nil {
			logger.Error("heartbeat failed", "error", err.Error())
			os.Exit(1)
		}
		processed, err := worker.ProcessOnce(ctx)
		if err != nil {
			logger.Error("single-pass cover task failed", "error", err.Error())
			os.Exit(1)
		}
		logger.Info("single-pass cover worker finished", "processed", processed)
		return
	}

	if err := worker.Run(ctx); err != nil {
		logger.Error("cover worker exited with error", "error", err.Error())
		os.Exit(1)
	}
}
