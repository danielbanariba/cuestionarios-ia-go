// Package app holds the use cases and the ports they depend on. It imports only
// the domain package and the standard library.
package app

import (
	"context"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// LessonRepository persists lessons. Adapters assign ID and CreatedAt.
type LessonRepository interface {
	Create(ctx context.Context, lesson domain.Lesson) (domain.Lesson, error)
	// Get returns domain.ErrNotFound when the lesson (or a malformed id) does not exist.
	Get(ctx context.Context, id string) (domain.Lesson, error)
	// List returns a page of summaries, newest first, and the total number of lessons.
	List(ctx context.Context, limit, offset int) ([]domain.LessonSummary, int, error)
}

// QuizRepository persists quizzes and their questions.
type QuizRepository interface {
	// CreatePending stores a quiz in status pending with no questions.
	CreatePending(ctx context.Context, lessonID string, requestedQuestions int) (domain.Quiz, error)
	// Get returns the quiz with its questions ordered by position, or domain.ErrNotFound.
	Get(ctx context.Context, id string) (domain.Quiz, error)
	// ListByLesson returns quiz summaries, newest first.
	ListByLesson(ctx context.Context, lessonID string) ([]domain.QuizSummary, error)
	// MarkReady stores the questions and moves a pending quiz to ready atomically.
	// It returns domain.ErrConflict when the quiz is not pending.
	MarkReady(ctx context.Context, id, model string, questions []domain.Question) error
	// MarkFailed moves a pending quiz to failed. It returns domain.ErrConflict when it is not pending.
	MarkFailed(ctx context.Context, id, message string) error
	// FailStalePending marks every pending quiz as failed and returns how many were changed.
	FailStalePending(ctx context.Context, message string) (int64, error)
}

// AttemptRepository persists graded attempts. Adapters assign ID and CreatedAt.
type AttemptRepository interface {
	Create(ctx context.Context, attempt domain.Attempt) (domain.Attempt, error)
}

// QuizGenerator produces quiz questions from a lesson. Its output is untrusted.
type QuizGenerator interface {
	Generate(ctx context.Context, in GenerateInput) (GenerateOutput, error)
	// Name identifies the model, for example "ollama/qwen3.6:27b".
	Name() string
}

// GenerateInput is what a generator needs to produce a quiz.
type GenerateInput struct {
	LessonTitle   string
	LessonContent string
	NumQuestions  int
}

// GenerateOutput is the raw, not yet validated result of a generator.
type GenerateOutput struct {
	Questions []GeneratedQuestion
}

// GeneratedQuestion is an unvalidated question as produced by a model.
type GeneratedQuestion struct {
	Prompt       string
	Options      []string
	CorrectIndex int
	Explanation  string
}

// RateLimiter decides whether a key may perform one more action now.
type RateLimiter interface {
	// Allow consumes one unit for key. When it is denied, retryAfter says how long to wait.
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}
