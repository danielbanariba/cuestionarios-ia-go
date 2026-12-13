// Command api wires configuration, adapters, the service and the HTTP server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/httpapi"
	llmanthropic "github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/anthropic"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/fake"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/ollama"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/postgres"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/ratelimit"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/config"
)

const (
	startupWait     = 30 * time.Second
	httpDrainTime   = 10 * time.Second
	jobsDrainTime   = 15 * time.Second
	rateLimitWindow = time.Hour
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	gin.SetMode(gin.ReleaseMode)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.Open(ctx, cfg.DatabaseURL, startupWait)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}

	limiter, closeLimiter, err := newLimiter(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeLimiter()

	generator := newGenerator(cfg)
	svc := app.NewService(app.Deps{
		Lessons:   postgres.NewLessonRepo(pool),
		Quizzes:   postgres.NewQuizRepo(pool),
		Attempts:  postgres.NewAttemptRepo(pool),
		Generator: generator,
		Limiter:   limiter,
		Logger:    log,
	}, app.Config{LLMTimeout: cfg.LLMTimeout, MaxConcurrency: cfg.LLMMaxConcurrent})

	// Quizzes still pending belong to a previous process that no longer runs them.
	if n, err := svc.RecoverInterrupted(ctx); err != nil {
		return err
	} else if n > 0 {
		log.Warn("marked quizzes left pending by a previous process as failed", "count", n)
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(svc, httpapi.Options{CORSOrigins: cfg.CORSOrigins, Logger: log, WebDir: cfg.WebDir}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "llm", generator.Name())
		serveErr <- srv.ListenAndServe()
	}()

	var runErr error
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("http server: %w", err)
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}

	// Stop accepting requests first so no new generation starts, then cancel the
	// running ones; they record "La generación se interrumpió." before we exit.
	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), httpDrainTime)
	defer cancelHTTP()
	if err := srv.Shutdown(httpCtx); err != nil {
		log.Error("http shutdown", "error", err)
	}
	jobsCtx, cancelJobs := context.WithTimeout(context.Background(), jobsDrainTime)
	defer cancelJobs()
	if err := svc.Shutdown(jobsCtx); err != nil {
		log.Error("generation jobs shutdown", "error", err)
	}
	return runErr
}

func newGenerator(cfg config.Config) app.QuizGenerator {
	switch cfg.LLMProvider {
	case config.ProviderOllama:
		return ollama.New(cfg.OllamaURL, cfg.OllamaModel, nil)
	case config.ProviderAnthropic:
		return llmanthropic.New(cfg.AnthropicModel)
	default:
		return fake.New()
	}
}

// newLimiter returns the Redis limiter when REDIS_URL is set, otherwise the in-memory one.
func newLimiter(ctx context.Context, cfg config.Config) (app.RateLimiter, func(), error) {
	if cfg.RedisURL == "" {
		return ratelimit.NewMemory(cfg.RateLimitPerHour, rateLimitWindow), func() {}, nil
	}
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, nil, fmt.Errorf("REDIS_URL: %w", err)
	}
	client := redis.NewClient(opts)
	deadline := time.Now().Add(startupWait)
	for {
		err = client.Ping(ctx).Err()
		if err == nil {
			break
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			_ = client.Close()
			return nil, nil, fmt.Errorf("ping redis: %w", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return ratelimit.NewRedis(client, "cuestionarios:ratelimit:quiz:", cfg.RateLimitPerHour, rateLimitWindow),
		func() { _ = client.Close() }, nil
}
