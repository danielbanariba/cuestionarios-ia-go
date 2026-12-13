// Package apptest provides in-memory fakes of every port in package app. It is
// only meant to be imported by tests.
package apptest

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// Memory is an in-memory implementation of the three repositories. All of them
// share one lock and one deterministic clock (one second per created row).
type Memory struct {
	mu         sync.Mutex
	seq        int
	clock      time.Time
	lessons    map[string]domain.Lesson
	quizzes    map[string]domain.Quiz
	attempts   []domain.Attempt
	readyCalls int

	Lessons  *LessonRepo
	Quizzes  *QuizRepo
	Attempts *AttemptRepo
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	m := &Memory{
		clock:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		lessons: map[string]domain.Lesson{},
		quizzes: map[string]domain.Quiz{},
	}
	m.Lessons = &LessonRepo{m}
	m.Quizzes = &QuizRepo{m}
	m.Attempts = &AttemptRepo{m}
	return m
}

// next returns a fresh UUID-shaped id (the HTTP layer rejects other shapes) and the
// next clock tick. kind distinguishes entity types in the first group.
func (m *Memory) next(kind int) (string, time.Time) {
	m.seq++
	m.clock = m.clock.Add(time.Second)
	return fmt.Sprintf("%08d-0000-4000-8000-%012d", kind, m.seq), m.clock
}

const (
	kindLesson = iota + 1
	kindQuiz
	kindQuestion
	kindAttempt
)

// AddLesson stores a valid lesson directly.
func (m *Memory) AddLesson(title string) domain.Lesson {
	l, err := m.Lessons.Create(context.Background(), domain.Lesson{
		Title:   title,
		Content: "Las goroutines son funciones ligeras. Los canales comunican goroutines entre sí. Select espera varios canales.",
	})
	if err != nil {
		panic(err)
	}
	return l
}

// AddQuiz stores a quiz in an arbitrary state, as a previous process might have left it.
func (m *Memory) AddQuiz(lessonID string, status domain.QuizStatus, errMsg string) domain.Quiz {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, at := m.next(kindQuiz)
	q := domain.Quiz{ID: id, LessonID: lessonID, Status: status, Error: errMsg, RequestedQuestions: 3, CreatedAt: at}
	m.quizzes[id] = q
	return q
}

// QuizCount is the number of stored quizzes in any state.
func (m *Memory) QuizCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.quizzes)
}

// AllQuizzes returns a copy of every stored quiz.
func (m *Memory) AllQuizzes() []domain.Quiz {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Quiz, 0, len(m.quizzes))
	for _, q := range m.quizzes {
		out = append(out, q)
	}
	return out
}

// ReadyCalls is how many times MarkReady succeeded.
func (m *Memory) ReadyCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.readyCalls
}

// AttemptCount is the number of stored attempts.
func (m *Memory) AttemptCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.attempts)
}

// LessonRepo implements app.LessonRepository.
type LessonRepo struct{ m *Memory }

func (r *LessonRepo) Create(_ context.Context, l domain.Lesson) (domain.Lesson, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	l.ID, l.CreatedAt = r.m.next(kindLesson)
	r.m.lessons[l.ID] = l
	return l, nil
}

func (r *LessonRepo) Get(_ context.Context, id string) (domain.Lesson, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	l, ok := r.m.lessons[id]
	if !ok {
		return domain.Lesson{}, domain.ErrNotFound
	}
	return l, nil
}

func (r *LessonRepo) List(_ context.Context, limit, offset int) ([]domain.LessonSummary, int, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	all := make([]domain.LessonSummary, 0, len(r.m.lessons))
	for _, l := range r.m.lessons {
		n := 0
		for _, q := range r.m.quizzes {
			if q.LessonID == l.ID {
				n++
			}
		}
		all = append(all, domain.LessonSummary{ID: l.ID, Title: l.Title, CreatedAt: l.CreatedAt, QuizCount: n})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	total := len(all)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	return all[offset:end], total, nil
}

// QuizRepo implements app.QuizRepository.
type QuizRepo struct{ m *Memory }

func (r *QuizRepo) CreatePending(_ context.Context, lessonID string, requested int) (domain.Quiz, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	if _, ok := r.m.lessons[lessonID]; !ok {
		return domain.Quiz{}, domain.ErrNotFound
	}
	id, at := r.m.next(kindQuiz)
	q := domain.Quiz{ID: id, LessonID: lessonID, Status: domain.StatusPending, RequestedQuestions: requested, CreatedAt: at}
	r.m.quizzes[id] = q
	return q, nil
}

func (r *QuizRepo) Get(_ context.Context, id string) (domain.Quiz, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	q, ok := r.m.quizzes[id]
	if !ok {
		return domain.Quiz{}, domain.ErrNotFound
	}
	q.Questions = append([]domain.Question(nil), q.Questions...)
	return q, nil
}

func (r *QuizRepo) ListByLesson(_ context.Context, lessonID string) ([]domain.QuizSummary, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	out := []domain.QuizSummary{}
	for _, q := range r.m.quizzes {
		if q.LessonID == lessonID {
			out = append(out, domain.QuizSummary{ID: q.ID, Status: q.Status, Model: q.Model, QuestionCount: len(q.Questions), CreatedAt: q.CreatedAt})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (r *QuizRepo) MarkReady(ctx context.Context, id, model string, questions []domain.Question) error {
	if err := ctx.Err(); err != nil { // a real database refuses work on a cancelled context
		return err
	}
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	q, ok := r.m.quizzes[id]
	if !ok {
		return domain.ErrNotFound
	}
	if q.Status != domain.StatusPending {
		return domain.ErrConflict
	}
	q.Status, q.Model, q.Error = domain.StatusReady, model, ""
	q.Questions = make([]domain.Question, len(questions))
	for i, qu := range questions {
		qu.ID, _ = r.m.next(kindQuestion)
		qu.Position = i
		q.Questions[i] = qu
	}
	r.m.quizzes[id] = q
	r.m.readyCalls++
	return nil
}

func (r *QuizRepo) MarkFailed(ctx context.Context, id, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	q, ok := r.m.quizzes[id]
	if !ok {
		return domain.ErrNotFound
	}
	if q.Status != domain.StatusPending {
		return domain.ErrConflict
	}
	q.Status, q.Error = domain.StatusFailed, message
	r.m.quizzes[id] = q
	return nil
}

func (r *QuizRepo) FailStalePending(_ context.Context, message string) (int64, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	var n int64
	for id, q := range r.m.quizzes {
		if q.Status == domain.StatusPending {
			q.Status, q.Error = domain.StatusFailed, message
			r.m.quizzes[id] = q
			n++
		}
	}
	return n, nil
}

// AttemptRepo implements app.AttemptRepository.
type AttemptRepo struct{ m *Memory }

func (r *AttemptRepo) Create(_ context.Context, a domain.Attempt) (domain.Attempt, error) {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	a.ID, a.CreatedAt = r.m.next(kindAttempt)
	r.m.attempts = append(r.m.attempts, a)
	return a, nil
}

// Generator is a controllable app.QuizGenerator. With a nil Fn it returns valid
// questions for the requested count.
type Generator struct {
	NameValue string
	Fn        func(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error)
	calls     atomic.Int64
}

func (g *Generator) Name() string {
	if g.NameValue == "" {
		return "fake/test"
	}
	return g.NameValue
}

// Calls is the number of Generate invocations so far.
func (g *Generator) Calls() int { return int(g.calls.Load()) }

func (g *Generator) Generate(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
	g.calls.Add(1)
	if g.Fn != nil {
		return g.Fn(ctx, in)
	}
	return ValidOutput(in.NumQuestions), nil
}

// ValidOutput returns n questions that pass domain validation; the correct
// answer of question i is option i%4.
func ValidOutput(n int) app.GenerateOutput {
	out := app.GenerateOutput{}
	for i := 0; i < n; i++ {
		out.Questions = append(out.Questions, app.GeneratedQuestion{
			Prompt:       fmt.Sprintf("Pregunta %d", i+1),
			Options:      []string{"Opción A", "Opción B", "Opción C", "Opción D"},
			CorrectIndex: i % 4,
			Explanation:  fmt.Sprintf("Explicación %d", i+1),
		})
	}
	return out
}

// Limiter is a controllable app.RateLimiter that records the keys it saw.
type Limiter struct {
	Deny       bool
	RetryAfter time.Duration
	Err        error

	mu   sync.Mutex
	keys []string
}

func (l *Limiter) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	l.mu.Lock()
	l.keys = append(l.keys, key)
	l.mu.Unlock()
	if l.Err != nil {
		return false, 0, l.Err
	}
	if l.Deny {
		return false, l.RetryAfter, nil
	}
	return true, 0, nil
}

// Keys returns the keys passed to Allow, in order.
func (l *Limiter) Keys() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.keys...)
}
