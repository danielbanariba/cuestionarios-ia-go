package app_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app/apptest"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

type env struct {
	svc     *app.Service
	mem     *apptest.Memory
	gen     *apptest.Generator
	limiter *apptest.Limiter
	lesson  domain.Lesson
}

func newEnv(t *testing.T, cfg app.Config) *env {
	t.Helper()
	mem := apptest.NewMemory()
	e := &env{mem: mem, gen: &apptest.Generator{}, limiter: &apptest.Limiter{}}
	if cfg.LLMTimeout == 0 {
		cfg.LLMTimeout = 5 * time.Second
	}
	e.svc = app.NewService(app.Deps{
		Lessons: mem.Lessons, Quizzes: mem.Quizzes, Attempts: mem.Attempts,
		Generator: e.gen, Limiter: e.limiter,
	}, cfg)
	e.lesson = mem.AddLesson("Concurrencia en Go")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := e.svc.Shutdown(ctx); err != nil {
			t.Errorf("cleanup shutdown: %v", err)
		}
	})
	return e
}

func (e *env) request(t *testing.T, n int) domain.Quiz {
	t.Helper()
	q, err := e.svc.RequestQuiz(context.Background(), e.lesson.ID, n, "1.2.3.4")
	if err != nil {
		t.Fatalf("RequestQuiz: %v", err)
	}
	return q
}

func (e *env) waitStatus(t *testing.T, id string, want domain.QuizStatus) domain.Quiz {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		q, err := e.svc.GetQuiz(context.Background(), id)
		if err != nil {
			t.Fatalf("GetQuiz: %v", err)
		}
		if q.Status == want {
			return q
		}
		if time.Now().After(deadline) {
			t.Fatalf("quiz %s stuck in %q (error %q), want %q", id, q.Status, q.Error, want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestRequestQuizGeneratesReadyQuiz(t *testing.T) {
	e := newEnv(t, app.Config{})
	e.gen.NameValue = "ollama/test-model"

	pending := e.request(t, 4)
	if pending.Status != domain.StatusPending || len(pending.Questions) != 0 || pending.RequestedQuestions != 4 {
		t.Fatalf("returned quiz must be an empty pending quiz, got %+v", pending)
	}

	q := e.waitStatus(t, pending.ID, domain.StatusReady)
	if q.Model != "ollama/test-model" || q.Error != "" {
		t.Fatalf("model/error = %q/%q", q.Model, q.Error)
	}
	if len(q.Questions) != 4 {
		t.Fatalf("questions = %d, want 4", len(q.Questions))
	}
	for i, qu := range q.Questions {
		if qu.Position != i || qu.ID == "" {
			t.Fatalf("question %d has position %d / id %q", i, qu.Position, qu.ID)
		}
	}
}

func TestGenerationFailureStoresNothing(t *testing.T) {
	validThenInvalid := apptest.ValidOutput(3)
	validThenInvalid.Questions[2].Options = validThenInvalid.Questions[2].Options[:3] // 3 options

	dup := apptest.ValidOutput(3)
	dup.Questions[0].Options = []string{"Igual", "igual", "C", "D"}

	badIndex := apptest.ValidOutput(3)
	badIndex.Questions[1].CorrectIndex = 4

	tests := []struct {
		name    string
		fn      func(context.Context, app.GenerateInput) (app.GenerateOutput, error)
		wantMsg string
	}{
		{"generator error", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return app.GenerateOutput{}, errors.New("connection refused")
		}, app.MsgGeneratorFailed},
		{"too few questions", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return apptest.ValidOutput(2), nil
		}, app.MsgWrongCount},
		{"too many questions", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return apptest.ValidOutput(4), nil
		}, app.MsgWrongCount},
		{"one question with three options", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return validThenInvalid, nil
		}, app.MsgInvalidQuestion},
		{"duplicate options ignoring case", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return dup, nil
		}, app.MsgInvalidQuestion},
		{"correct index out of range", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			return badIndex, nil
		}, app.MsgInvalidQuestion},
		{"generator panics", func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
			panic("boom")
		}, app.MsgInternalFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, app.Config{})
			e.gen.Fn = tt.fn
			id := e.request(t, 3).ID

			q := e.waitStatus(t, id, domain.StatusFailed)
			if q.Error != tt.wantMsg {
				t.Fatalf("error = %q, want %q", q.Error, tt.wantMsg)
			}
			if len(q.Questions) != 0 || e.mem.ReadyCalls() != 0 {
				t.Fatalf("nothing may be stored on failure: questions=%d readyCalls=%d", len(q.Questions), e.mem.ReadyCalls())
			}
		})
	}
}

func TestGenerationTimeoutFailsQuiz(t *testing.T) {
	e := newEnv(t, app.Config{LLMTimeout: 30 * time.Millisecond})
	e.gen.Fn = func(ctx context.Context, _ app.GenerateInput) (app.GenerateOutput, error) {
		<-ctx.Done()
		return app.GenerateOutput{}, ctx.Err()
	}
	q := e.waitStatus(t, e.request(t, 3).ID, domain.StatusFailed)
	if q.Error != app.MsgTimeout {
		t.Fatalf("error = %q, want the timeout message", q.Error)
	}
}

func TestRateLimitDeniedCreatesNothing(t *testing.T) {
	e := newEnv(t, app.Config{})
	e.limiter.Deny, e.limiter.RetryAfter = true, 42*time.Second

	_, err := e.svc.RequestQuiz(context.Background(), e.lesson.ID, 5, "9.9.9.9")
	var rl *app.RateLimitedError
	if !errors.As(err, &rl) || rl.RetryAfter != 42*time.Second {
		t.Fatalf("err = %v, want RateLimitedError with 42s", err)
	}
	if e.mem.QuizCount() != 0 || e.gen.Calls() != 0 {
		t.Fatalf("quizzes=%d generator calls=%d, want none", e.mem.QuizCount(), e.gen.Calls())
	}
	if keys := e.limiter.Keys(); len(keys) != 1 || keys[0] != "9.9.9.9" {
		t.Fatalf("limiter keys = %v, want the client key", keys)
	}
}

func TestRateLimiterFailureRejectsRequest(t *testing.T) {
	e := newEnv(t, app.Config{})
	e.limiter.Err = errors.New("redis down")
	_, err := e.svc.RequestQuiz(context.Background(), e.lesson.ID, 5, "k")
	if err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want a plain internal error", err)
	}
	if e.mem.QuizCount() != 0 {
		t.Fatal("no quiz may be created when the limiter cannot decide")
	}
}

func TestRequestQuizRejectsBadInputWithoutSideEffects(t *testing.T) {
	e := newEnv(t, app.Config{})
	for _, n := range []int{0, 2, 11} {
		_, err := e.svc.RequestQuiz(context.Background(), e.lesson.ID, n, "k")
		var ve *domain.ValidationError
		if !errors.As(err, &ve) || ve.Fields["num_questions"] == "" {
			t.Errorf("n=%d: err = %v, want validation error on num_questions", n, err)
		}
	}
	_, err := e.svc.RequestQuiz(context.Background(), "missing", 5, "k")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown lesson: err = %v, want ErrNotFound", err)
	}
	// A rejected request must not burn the caller's rate-limit budget.
	if len(e.limiter.Keys()) != 0 || e.mem.QuizCount() != 0 {
		t.Fatalf("limiter calls=%d quizzes=%d, want none", len(e.limiter.Keys()), e.mem.QuizCount())
	}
}

func answersFor(q domain.Quiz, pick func(domain.Question) int) []domain.Answer {
	out := make([]domain.Answer, 0, len(q.Questions))
	for _, qu := range q.Questions {
		out = append(out, domain.Answer{QuestionID: qu.ID, SelectedIndex: pick(qu)})
	}
	return out
}

func TestSubmitAttemptScoresAndStores(t *testing.T) {
	e := newEnv(t, app.Config{})
	q := e.waitStatus(t, e.request(t, 4).ID, domain.StatusReady)

	// Answer the first two correctly and the others wrongly.
	i := 0
	answers := answersFor(q, func(qu domain.Question) int {
		defer func() { i++ }()
		if i < 2 {
			return qu.CorrectIndex
		}
		return (qu.CorrectIndex + 1) % 4
	})
	a, err := e.svc.SubmitAttempt(context.Background(), q.ID, answers)
	if err != nil {
		t.Fatal(err)
	}
	if a.Score != 2 || a.Total != 4 || a.ID == "" || len(a.Results) != 4 {
		t.Fatalf("attempt = score %d/%d id %q results %d", a.Score, a.Total, a.ID, len(a.Results))
	}
	if e.mem.AttemptCount() != 1 {
		t.Fatalf("stored attempts = %d, want 1", e.mem.AttemptCount())
	}

	// An invalid submission must not be stored.
	_, err = e.svc.SubmitAttempt(context.Background(), q.ID, answers[:3])
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want validation error", err)
	}
	if _, err := e.svc.SubmitAttempt(context.Background(), "missing", answers); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown quiz: err = %v, want ErrNotFound", err)
	}
	if e.mem.AttemptCount() != 1 {
		t.Fatalf("rejected attempts were stored: %d", e.mem.AttemptCount())
	}
}

func TestAttemptsRejectedOnPendingAndFailedQuizzes(t *testing.T) {
	e := newEnv(t, app.Config{})
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	e.gen.Fn = func(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
		started <- struct{}{}
		select {
		case <-release:
			return app.GenerateOutput{}, errors.New("model exploded")
		case <-ctx.Done():
			return app.GenerateOutput{}, ctx.Err()
		}
	}
	id := e.request(t, 3).ID
	<-started

	someAnswers := []domain.Answer{{QuestionID: "x", SelectedIndex: 0}}
	if _, err := e.svc.SubmitAttempt(context.Background(), id, someAnswers); !errors.Is(err, domain.ErrQuizNotReady) {
		t.Fatalf("pending quiz: err = %v, want ErrQuizNotReady", err)
	}
	close(release)
	e.waitStatus(t, id, domain.StatusFailed)
	if _, err := e.svc.SubmitAttempt(context.Background(), id, someAnswers); !errors.Is(err, domain.ErrQuizNotReady) {
		t.Fatalf("failed quiz: err = %v, want ErrQuizNotReady", err)
	}
	if e.mem.AttemptCount() != 0 {
		t.Fatal("no attempt may be stored for a quiz that is not ready")
	}
}

func TestRecoverInterruptedFailsOnlyPendingQuizzes(t *testing.T) {
	e := newEnv(t, app.Config{})
	p1 := e.mem.AddQuiz(e.lesson.ID, domain.StatusPending, "")
	p2 := e.mem.AddQuiz(e.lesson.ID, domain.StatusPending, "")
	ready := e.mem.AddQuiz(e.lesson.ID, domain.StatusReady, "")
	failed := e.mem.AddQuiz(e.lesson.ID, domain.StatusFailed, "otro motivo")

	n, err := e.svc.RecoverInterrupted(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("RecoverInterrupted = %d, %v; want 2, nil", n, err)
	}
	check := func(id string, wantStatus domain.QuizStatus, wantErr string) {
		t.Helper()
		q, _ := e.svc.GetQuiz(context.Background(), id)
		if q.Status != wantStatus || q.Error != wantErr {
			t.Errorf("quiz %s = %s/%q, want %s/%q", id, q.Status, q.Error, wantStatus, wantErr)
		}
	}
	check(p1.ID, domain.StatusFailed, app.MsgInterrupted)
	check(p2.ID, domain.StatusFailed, app.MsgInterrupted)
	check(ready.ID, domain.StatusReady, "")
	check(failed.ID, domain.StatusFailed, "otro motivo")
}

func TestShutdownCancelsRunningAndWaitingJobs(t *testing.T) {
	mem := apptest.NewMemory()
	gen := &apptest.Generator{}
	started := make(chan struct{}, 2)
	gen.Fn = func(ctx context.Context, _ app.GenerateInput) (app.GenerateOutput, error) {
		started <- struct{}{}
		<-ctx.Done()
		return app.GenerateOutput{}, ctx.Err()
	}
	svc := app.NewService(app.Deps{
		Lessons: mem.Lessons, Quizzes: mem.Quizzes, Attempts: mem.Attempts,
		Generator: gen, Limiter: &apptest.Limiter{},
	}, app.Config{LLMTimeout: time.Minute, MaxConcurrency: 1})
	lesson := mem.AddLesson("Lección")

	running, err := svc.RequestQuiz(context.Background(), lesson.ID, 3, "k")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	waiting, err := svc.RequestQuiz(context.Background(), lesson.ID, 3, "k")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := svc.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, id := range []string{running.ID, waiting.ID} {
		q, _ := svc.GetQuiz(context.Background(), id)
		if q.Status != domain.StatusFailed || q.Error != app.MsgInterrupted {
			t.Errorf("quiz %s = %s/%q, want failed/%q", id, q.Status, q.Error, app.MsgInterrupted)
		}
	}
	if gen.Calls() != 1 {
		t.Errorf("generator calls = %d; the waiting job must never start generating", gen.Calls())
	}

	before := mem.QuizCount()
	if _, err := svc.RequestQuiz(context.Background(), lesson.ID, 3, "k"); !errors.Is(err, app.ErrShuttingDown) {
		t.Errorf("RequestQuiz after Shutdown: err = %v, want ErrShuttingDown", err)
	}
	if mem.QuizCount() != before {
		t.Error("a quiz was created after shutdown")
	}
	if err := svc.Shutdown(ctx); err != nil {
		t.Errorf("second Shutdown must be harmless: %v", err)
	}
}

func TestShutdownReportsStuckJobs(t *testing.T) {
	mem := apptest.NewMemory()
	block := make(chan struct{})
	started := make(chan struct{})
	gen := &apptest.Generator{Fn: func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
		close(started)
		<-block // ignores cancellation, like a misbehaving adapter
		return app.GenerateOutput{}, errors.New("late")
	}}
	svc := app.NewService(app.Deps{Lessons: mem.Lessons, Quizzes: mem.Quizzes, Attempts: mem.Attempts,
		Generator: gen, Limiter: &apptest.Limiter{}}, app.Config{})
	lesson := mem.AddLesson("Lección")
	if _, err := svc.RequestQuiz(context.Background(), lesson.ID, 3, "k"); err != nil {
		t.Fatal(err)
	}
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := svc.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want deadline exceeded so the caller knows jobs are still running", err)
	}
	close(block)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	if err := svc.Shutdown(ctx2); err != nil {
		t.Fatalf("Shutdown after release: %v", err)
	}
}

func TestMaxConcurrencyKeepsWaitingJobsPending(t *testing.T) {
	e := newEnv(t, app.Config{MaxConcurrency: 1})
	release := make(chan struct{})
	var running, maxRunning atomic.Int32
	e.gen.Fn = func(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
		cur := running.Add(1)
		defer running.Add(-1)
		for {
			m := maxRunning.Load()
			if cur <= m || maxRunning.CompareAndSwap(m, cur) {
				break
			}
		}
		select {
		case <-release:
		case <-ctx.Done():
			return app.GenerateOutput{}, ctx.Err()
		}
		return apptest.ValidOutput(in.NumQuestions), nil
	}
	ids := []string{e.request(t, 3).ID, e.request(t, 3).ID, e.request(t, 3).ID}

	// Give the two waiting jobs a chance to (wrongly) start.
	time.Sleep(50 * time.Millisecond)
	if e.gen.Calls() != 1 {
		t.Fatalf("generator calls = %d, want 1 while the slot is taken", e.gen.Calls())
	}
	for _, id := range ids[1:] {
		if q, _ := e.svc.GetQuiz(context.Background(), id); q.Status != domain.StatusPending {
			t.Fatalf("waiting quiz %s is %s, want pending", id, q.Status)
		}
	}

	close(release)
	for _, id := range ids {
		e.waitStatus(t, id, domain.StatusReady)
	}
	if got := maxRunning.Load(); got != 1 {
		t.Fatalf("max concurrent generations = %d, want 1", got)
	}
}

func TestListLessonsValidatesPaging(t *testing.T) {
	e := newEnv(t, app.Config{})
	for _, tc := range []struct {
		limit, offset int
		field         string
	}{{0, 0, "limit"}, {101, 0, "limit"}, {20, -1, "offset"}} {
		_, _, err := e.svc.ListLessons(context.Background(), tc.limit, tc.offset)
		var ve *domain.ValidationError
		if !errors.As(err, &ve) || ve.Fields[tc.field] == "" {
			t.Errorf("limit=%d offset=%d: err = %v, want error on %s", tc.limit, tc.offset, err, tc.field)
		}
	}
	items, total, err := e.svc.ListLessons(context.Background(), 100, 0)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("ListLessons = %d items, total %d, err %v", len(items), total, err)
	}
}

func TestCreateLessonValidates(t *testing.T) {
	e := newEnv(t, app.Config{})
	_, err := e.svc.CreateLesson(context.Background(), "ab", "corto")
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Fatalf("err = %v, want validation error on title and content", err)
	}
	if _, total, _ := e.svc.ListLessons(context.Background(), 10, 0); total != 1 {
		t.Fatalf("an invalid lesson was stored (total %d)", total)
	}
}

func TestListQuizzesByLessonChecksLesson(t *testing.T) {
	e := newEnv(t, app.Config{})
	if _, err := e.svc.ListQuizzesByLesson(context.Background(), "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	items, err := e.svc.ListQuizzesByLesson(context.Background(), e.lesson.ID)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("items = %v, err = %v; want an empty, non-nil list", items, err)
	}
}

func TestConcurrentRequestsAreSafe(t *testing.T) {
	// Exercises the service under -race with many simultaneous requests and a shutdown.
	e := newEnv(t, app.Config{MaxConcurrency: 3})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.svc.RequestQuiz(context.Background(), e.lesson.ID, 3, "k")
		}()
	}
	wg.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := e.svc.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range e.mem.AllQuizzes() {
		if q.Status == domain.StatusPending {
			t.Fatalf("quiz %s still pending after shutdown", q.ID)
		}
	}
}
