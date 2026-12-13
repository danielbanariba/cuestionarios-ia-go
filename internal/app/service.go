package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// Spanish messages stored in Quiz.Error when generation fails.
const (
	MsgInterrupted      = "La generación se interrumpió."
	MsgTimeout          = "La generación tardó demasiado y se canceló. Intenta de nuevo."
	MsgGeneratorFailed  = "No se pudo generar el cuestionario. Intenta de nuevo más tarde."
	MsgWrongCount       = "El modelo devolvió una cantidad de preguntas distinta a la solicitada. Intenta de nuevo."
	MsgInvalidQuestion  = "El modelo devolvió una pregunta inválida. Intenta de nuevo."
	MsgInternalFailure  = "Ocurrió un error interno al generar el cuestionario. Intenta de nuevo."
	defaultPersistLimit = 10 * time.Second
)

// ErrShuttingDown is returned when work is requested after Shutdown started.
var ErrShuttingDown = errors.New("service is shutting down")

// RateLimitedError is returned when the caller exceeded the generation rate limit.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited: retry after %s", e.RetryAfter)
}

// Config tunes the asynchronous generation.
type Config struct {
	// LLMTimeout bounds one Generate call (the wait for a free slot is not counted).
	LLMTimeout time.Duration
	// MaxConcurrency bounds simultaneous Generate calls; waiting jobs stay pending.
	MaxConcurrency int
	// PersistTimeout bounds the final database writes of a job, which run even
	// after the job's own context was cancelled. Zero means 10s.
	PersistTimeout time.Duration
}

// Deps are the ports the Service needs.
type Deps struct {
	Lessons   LessonRepository
	Quizzes   QuizRepository
	Attempts  AttemptRepository
	Generator QuizGenerator
	Limiter   RateLimiter
	Logger    *slog.Logger
}

// Service implements the use cases.
type Service struct {
	d   Deps
	cfg Config
	log *slog.Logger

	baseCtx context.Context
	cancel  context.CancelFunc
	sem     chan struct{}

	mu     sync.Mutex // guards closed and orders wg.Add before wg.Wait
	closed bool
	wg     sync.WaitGroup
}

// NewService builds a Service. Call Shutdown to stop background jobs.
func NewService(d Deps, cfg Config) *Service {
	if cfg.MaxConcurrency < 1 {
		cfg.MaxConcurrency = 1
	}
	if cfg.LLMTimeout <= 0 {
		cfg.LLMTimeout = 180 * time.Second
	}
	if cfg.PersistTimeout <= 0 {
		cfg.PersistTimeout = defaultPersistLimit
	}
	log := d.Logger
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		d:       d,
		cfg:     cfg,
		log:     log,
		baseCtx: ctx,
		cancel:  cancel,
		sem:     make(chan struct{}, cfg.MaxConcurrency),
	}
}

// GeneratorName returns the name of the configured model.
func (s *Service) GeneratorName() string { return s.d.Generator.Name() }

// RecoverInterrupted marks quizzes left pending by a previous process as failed.
// Call it once at startup, before serving requests.
func (s *Service) RecoverInterrupted(ctx context.Context) (int64, error) {
	n, err := s.d.Quizzes.FailStalePending(ctx, MsgInterrupted)
	if err != nil {
		return 0, fmt.Errorf("fail stale pending quizzes: %w", err)
	}
	return n, nil
}

// Shutdown cancels in-flight and waiting generations, marks them failed and
// waits for the jobs to finish or for ctx to expire.
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for generation jobs: %w", ctx.Err())
	}
}

// CreateLesson validates and stores a lesson.
func (s *Service) CreateLesson(ctx context.Context, title, content string) (domain.Lesson, error) {
	lesson, err := domain.NewLesson(title, content)
	if err != nil {
		return domain.Lesson{}, err
	}
	return s.d.Lessons.Create(ctx, lesson)
}

// GetLesson returns a lesson or domain.ErrNotFound.
func (s *Service) GetLesson(ctx context.Context, id string) (domain.Lesson, error) {
	return s.d.Lessons.Get(ctx, id)
}

// ListLessons returns a page of lesson summaries (limit 1..100, offset >= 0).
func (s *Service) ListLessons(ctx context.Context, limit, offset int) ([]domain.LessonSummary, int, error) {
	fields := map[string]string{}
	if limit < 1 || limit > 100 {
		fields["limit"] = "El límite debe estar entre 1 y 100."
	}
	if offset < 0 {
		fields["offset"] = "El desplazamiento no puede ser negativo."
	}
	if len(fields) > 0 {
		return nil, 0, &domain.ValidationError{Fields: fields}
	}
	return s.d.Lessons.List(ctx, limit, offset)
}

// RequestQuiz validates the request, checks the lesson exists, applies the rate
// limit for clientKey, stores a pending quiz and starts the generation in the
// background. It returns immediately with the pending quiz.
func (s *Service) RequestQuiz(ctx context.Context, lessonID string, numQuestions int, clientKey string) (domain.Quiz, error) {
	if err := domain.ValidateNumQuestions(numQuestions); err != nil {
		return domain.Quiz{}, err
	}
	lesson, err := s.d.Lessons.Get(ctx, lessonID)
	if err != nil {
		return domain.Quiz{}, err
	}
	// The rate limit is consumed only for requests that would otherwise be accepted.
	allowed, retryAfter, err := s.d.Limiter.Allow(ctx, clientKey)
	if err != nil {
		return domain.Quiz{}, fmt.Errorf("rate limiter: %w", err)
	}
	if !allowed {
		return domain.Quiz{}, &RateLimitedError{RetryAfter: retryAfter}
	}

	if !s.beginJob() {
		return domain.Quiz{}, ErrShuttingDown
	}
	quiz, err := s.d.Quizzes.CreatePending(ctx, lesson.ID, numQuestions)
	if err != nil {
		s.wg.Done()
		return domain.Quiz{}, err
	}
	go s.runJob(quiz.ID, lesson, numQuestions)
	return quiz, nil
}

// beginJob registers a background job unless the service is shutting down.
func (s *Service) beginJob() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.wg.Add(1)
	return true
}

// ListQuizzesByLesson returns the quiz summaries of an existing lesson, newest first.
func (s *Service) ListQuizzesByLesson(ctx context.Context, lessonID string) ([]domain.QuizSummary, error) {
	if _, err := s.d.Lessons.Get(ctx, lessonID); err != nil {
		return nil, err
	}
	return s.d.Quizzes.ListByLesson(ctx, lessonID)
}

// GetQuiz returns a quiz with its questions (including answer material; the
// transport layer decides what to expose).
func (s *Service) GetQuiz(ctx context.Context, id string) (domain.Quiz, error) {
	return s.d.Quizzes.Get(ctx, id)
}

// SubmitAttempt grades answers against a ready quiz and stores the attempt.
func (s *Service) SubmitAttempt(ctx context.Context, quizID string, answers []domain.Answer) (domain.Attempt, error) {
	quiz, err := s.d.Quizzes.Get(ctx, quizID)
	if err != nil {
		return domain.Attempt{}, err
	}
	attempt, err := domain.GradeAttempt(quiz, answers)
	if err != nil {
		return domain.Attempt{}, err
	}
	return s.d.Attempts.Create(ctx, attempt)
}

// runJob generates, validates and stores one quiz. It never panics out.
func (s *Service) runJob(quizID string, lesson domain.Lesson, n int) {
	defer s.wg.Done()
	log := s.log.With("quiz_id", quizID, "model", s.d.Generator.Name())
	defer func() {
		if r := recover(); r != nil {
			log.Error("quiz generation panicked", "panic", fmt.Sprint(r))
			s.fail(log, quizID, MsgInternalFailure)
		}
	}()

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-s.baseCtx.Done():
		s.fail(log, quizID, MsgInterrupted)
		return
	}
	// select picks at random when both cases are ready, so a job that won the slot
	// during shutdown must still not start generating.
	if s.baseCtx.Err() != nil {
		s.fail(log, quizID, MsgInterrupted)
		return
	}

	started := time.Now()
	genCtx, cancel := context.WithTimeout(s.baseCtx, s.cfg.LLMTimeout)
	out, err := s.d.Generator.Generate(genCtx, GenerateInput{
		LessonTitle:   lesson.Title,
		LessonContent: lesson.Content,
		NumQuestions:  n,
	})
	timedOut := errors.Is(genCtx.Err(), context.DeadlineExceeded)
	cancel()

	if err != nil {
		switch {
		case s.baseCtx.Err() != nil:
			log.Warn("quiz generation interrupted by shutdown")
			s.fail(log, quizID, MsgInterrupted)
		case timedOut:
			log.Warn("quiz generation timed out", "timeout", s.cfg.LLMTimeout)
			s.fail(log, quizID, MsgTimeout)
		default:
			log.Error("quiz generation failed", "error", err)
			s.fail(log, quizID, MsgGeneratorFailed)
		}
		return
	}

	questions, msg := validateGenerated(out, n, log)
	if msg != "" {
		s.fail(log, quizID, msg)
		return
	}

	pctx, pcancel := s.persistContext()
	defer pcancel()
	if err := s.d.Quizzes.MarkReady(pctx, quizID, s.d.Generator.Name(), questions); err != nil {
		log.Error("storing generated questions failed", "error", err)
		s.fail(log, quizID, MsgInternalFailure)
		return
	}
	log.Info("quiz ready", "questions", len(questions), "duration", time.Since(started))
}

// validateGenerated enforces the question count and validates every question.
// On failure it returns the Spanish message to store and no questions.
func validateGenerated(out GenerateOutput, want int, log *slog.Logger) ([]domain.Question, string) {
	if len(out.Questions) != want {
		log.Error("generator returned the wrong number of questions", "want", want, "got", len(out.Questions))
		return nil, MsgWrongCount
	}
	questions := make([]domain.Question, 0, want)
	for i, g := range out.Questions {
		q, err := domain.NewQuestion(g.Prompt, g.Options, g.CorrectIndex, g.Explanation)
		if err != nil {
			log.Error("generator returned an invalid question", "index", i, "error", err)
			return nil, MsgInvalidQuestion
		}
		q.Position = i
		questions = append(questions, q)
	}
	return questions, ""
}

// persistContext returns a context for final writes that survives the cancellation
// of baseCtx, so jobs interrupted by shutdown can still record their failure.
func (s *Service) persistContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(s.baseCtx), s.cfg.PersistTimeout)
}

func (s *Service) fail(log *slog.Logger, quizID, msg string) {
	ctx, cancel := s.persistContext()
	defer cancel()
	if err := s.d.Quizzes.MarkFailed(ctx, quizID, msg); err != nil {
		log.Error("marking quiz as failed", "error", err)
	}
}
