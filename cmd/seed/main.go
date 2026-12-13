// Command seed inserts three demo lessons when the lessons table is empty.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/postgres"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/seed"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("seed failed", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.Open(ctx, url, 30*time.Second)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	n, err := seed.Run(ctx, postgres.NewLessonRepo(pool))
	if err != nil {
		return err
	}
	if n == 0 {
		log.Info("lessons table is not empty; nothing to seed")
		return nil
	}
	log.Info("seeded demo lessons", "count", n)
	return nil
}
