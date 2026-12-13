package postgres_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/postgres"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/seed"
)

// newPool returns a pool whose search_path is a private schema, so tests do not
// see each other's rows (FailStalePending, List and counts are global queries).
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set: skipping PostgreSQL integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	schema := "t_" + hex.EncodeToString(buf)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return pool
}

type repos struct {
	pool     *pgxpool.Pool
	lessons  *postgres.LessonRepo
	quizzes  *postgres.QuizRepo
	attempts *postgres.AttemptRepo
}

func newRepos(t *testing.T) *repos {
	t.Helper()
	pool := newPool(t)
	if err := postgres.Migrate(context.Background(), pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &repos{pool, postgres.NewLessonRepo(pool), postgres.NewQuizRepo(pool), postgres.NewAttemptRepo(pool)}
}

func (r *repos) lesson(t *testing.T, title string) domain.Lesson {
	t.Helper()
	l, err := r.lessons.Create(context.Background(), domain.Lesson{Title: title, Content: "Contenido de la lección «" + title + "» con acentos: ñandú."})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond) // distinct created_at values make ordering assertions meaningful
	return l
}

func (r *repos) pending(t *testing.T, lessonID string) domain.Quiz {
	t.Helper()
	q, err := r.quizzes.CreatePending(context.Background(), lessonID, 3)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	return q
}

func questions(n int) []domain.Question {
	out := make([]domain.Question, n)
	for i := range out {
		out[i] = domain.Question{
			Prompt:       "¿Pregunta número " + string(rune('A'+i)) + "?",
			Options:      []string{"uno", "dos, con coma", `tres "comillas"`, "cuatro {llaves}"},
			CorrectIndex: i % 4,
			Explanation:  "Porque sí " + string(rune('A'+i)) + ".",
		}
	}
	return out
}

func TestMigrateTwiceIsIdempotent(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := postgres.Migrate(ctx, pool); err != nil {
			t.Fatalf("Migrate run %d: %v", i+1, err)
		}
	}
	var versions, distinct int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(DISTINCT version) FROM schema_migrations`).Scan(&versions, &distinct); err != nil {
		t.Fatal(err)
	}
	if versions == 0 || versions != distinct {
		t.Fatalf("schema_migrations rows = %d (distinct %d); each migration must be recorded exactly once", versions, distinct)
	}
	for _, table := range []string{"lessons", "quizzes", "questions", "attempts", "attempt_answers"} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil || !exists {
			t.Errorf("table %s missing (err %v)", table, err)
		}
	}
}

func TestMigrateConcurrentStartup(t *testing.T) {
	pool := newPool(t)
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- postgres.Migrate(context.Background(), pool)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Migrate failed: %v", err)
		}
	}
}

func TestLessonCreateGetList(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	a := r.lesson(t, "Primera")
	b := r.lesson(t, "Segunda")
	c := r.lesson(t, "Tercera")
	if a.ID == "" || a.CreatedAt.IsZero() || a.CreatedAt.Location() != time.UTC {
		t.Fatalf("Create must return id and a UTC timestamp: %+v", a)
	}

	got, err := r.lessons.Get(ctx, b.ID)
	if err != nil || got.Title != "Segunda" || got.Content != b.Content || !got.CreatedAt.Equal(b.CreatedAt) {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	for _, id := range []string{"00000000-0000-4000-8000-000000000000", "not-a-uuid", ""} {
		if _, err := r.lessons.Get(ctx, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Get(%q) err = %v, want ErrNotFound", id, err)
		}
	}

	// Two quizzes on the first lesson (one failed, one pending), none on the others.
	q1 := r.pending(t, a.ID)
	r.pending(t, a.ID)
	if err := r.quizzes.MarkFailed(ctx, q1.ID, "falló"); err != nil {
		t.Fatal(err)
	}

	items, total, err := r.lessons.List(ctx, 20, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("List = %d items, total %d, err %v", len(items), total, err)
	}
	wantOrder := []string{c.ID, b.ID, a.ID}
	for i, it := range items {
		if it.ID != wantOrder[i] {
			t.Fatalf("item %d = %s, want %s (newest first)", i, it.Title, wantOrder[i])
		}
	}
	if items[2].QuizCount != 2 || items[0].QuizCount != 0 || items[1].QuizCount != 0 {
		t.Fatalf("quiz counts = %d,%d,%d; want 0,0,2 (a lesson with 2 quizzes must not be duplicated by the join)",
			items[0].QuizCount, items[1].QuizCount, items[2].QuizCount)
	}

	page, total, err := r.lessons.List(ctx, 1, 1)
	if err != nil || total != 3 || len(page) != 1 || page[0].ID != b.ID {
		t.Fatalf("page = %+v total %d err %v; want the middle lesson", page, total, err)
	}
	empty, total, err := r.lessons.List(ctx, 10, 50)
	if err != nil || total != 3 || empty == nil || len(empty) != 0 {
		t.Fatalf("offset past the end = %v total %d err %v; want an empty non-nil page", empty, total, err)
	}
}

func TestQuizPendingReadyLifecycle(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	lesson := r.lesson(t, "Lección")

	q := r.pending(t, lesson.ID)
	got, err := r.quizzes.Get(ctx, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusPending || got.Error != "" || got.Model != "" || len(got.Questions) != 0 ||
		got.RequestedQuestions != 3 || got.LessonID != lesson.ID {
		t.Fatalf("pending quiz = %+v", got)
	}

	qs := questions(3)
	if err := r.quizzes.MarkReady(ctx, q.ID, "ollama/qwen3.6:27b", qs); err != nil {
		t.Fatal(err)
	}
	got, err = r.quizzes.Get(ctx, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.StatusReady || got.Model != "ollama/qwen3.6:27b" || got.Error != "" || len(got.Questions) != 3 {
		t.Fatalf("ready quiz = %+v", got)
	}
	seen := map[string]bool{}
	for i, gq := range got.Questions {
		want := qs[i]
		if gq.Position != i || gq.Prompt != want.Prompt || gq.CorrectIndex != want.CorrectIndex || gq.Explanation != want.Explanation {
			t.Fatalf("question %d = %+v, want %+v at position %d", i, gq, want, i)
		}
		if len(gq.Options) != 4 || gq.Options[1] != "dos, con coma" || gq.Options[2] != `tres "comillas"` || gq.Options[3] != "cuatro {llaves}" {
			t.Fatalf("question %d options mangled: %q", i, gq.Options)
		}
		if gq.ID == "" || seen[gq.ID] {
			t.Fatalf("question %d id %q is empty or repeated", i, gq.ID)
		}
		seen[gq.ID] = true
	}

	// A second MarkReady (or a late MarkFailed) must not touch a ready quiz.
	if err := r.quizzes.MarkReady(ctx, q.ID, "other", questions(3)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second MarkReady err = %v, want ErrConflict", err)
	}
	if err := r.quizzes.MarkFailed(ctx, q.ID, "late"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("MarkFailed on ready err = %v, want ErrConflict", err)
	}
	again, _ := r.quizzes.Get(ctx, q.ID)
	if len(again.Questions) != 3 || again.Model != "ollama/qwen3.6:27b" || again.Status != domain.StatusReady {
		t.Fatalf("a rejected transition changed the quiz: %+v", again)
	}
}

func TestMarkReadyIsAtomic(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	q := r.pending(t, r.lesson(t, "Lección").ID)

	bad := questions(3)
	bad[2].Options = bad[2].Options[:3] // violates the 4-options CHECK on the third insert
	if err := r.quizzes.MarkReady(ctx, q.ID, "m", bad); err == nil {
		t.Fatal("want an error from the database constraint")
	}
	got, _ := r.quizzes.Get(ctx, q.ID)
	if got.Status != domain.StatusPending || len(got.Questions) != 0 || got.Model != "" {
		t.Fatalf("a failed MarkReady left partial state: %+v", got)
	}
}

func TestMarkFailedAndNotFound(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	q := r.pending(t, r.lesson(t, "Lección").ID)

	if err := r.quizzes.MarkFailed(ctx, q.ID, "La generación se interrumpió."); err != nil {
		t.Fatal(err)
	}
	got, _ := r.quizzes.Get(ctx, q.ID)
	if got.Status != domain.StatusFailed || got.Error != "La generación se interrumpió." {
		t.Fatalf("failed quiz = %+v", got)
	}
	if err := r.quizzes.MarkFailed(ctx, q.ID, "again"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second MarkFailed err = %v, want ErrConflict", err)
	}
	if err := r.quizzes.MarkFailed(ctx, "00000000-0000-4000-8000-000000000000", "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown id err = %v, want ErrNotFound", err)
	}
	if err := r.quizzes.MarkReady(ctx, "nope", "m", questions(3)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("malformed id err = %v, want ErrNotFound", err)
	}
	if _, err := r.quizzes.Get(ctx, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get unknown err = %v, want ErrNotFound", err)
	}
	if _, err := r.quizzes.CreatePending(ctx, "00000000-0000-4000-8000-000000000000", 5); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("CreatePending for a missing lesson err = %v, want ErrNotFound", err)
	}
}

func TestListByLessonNewestFirstWithCounts(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	lesson := r.lesson(t, "Lección")
	other := r.lesson(t, "Otra")

	old := r.pending(t, lesson.ID)
	mid := r.pending(t, lesson.ID)
	newest := r.pending(t, lesson.ID)
	r.pending(t, other.ID)
	if err := r.quizzes.MarkReady(ctx, old.ID, "fake/x", questions(3)); err != nil {
		t.Fatal(err)
	}
	if err := r.quizzes.MarkFailed(ctx, mid.ID, "boom"); err != nil {
		t.Fatal(err)
	}

	items, err := r.quizzes.ListByLesson(ctx, lesson.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].ID != newest.ID || items[1].ID != mid.ID || items[2].ID != old.ID {
		t.Fatalf("items = %+v, want newest, mid, old of this lesson only", items)
	}
	if items[2].QuestionCount != 3 || items[2].Model != "fake/x" || items[2].Status != domain.StatusReady ||
		items[1].QuestionCount != 0 || items[1].Status != domain.StatusFailed || items[0].Status != domain.StatusPending {
		t.Fatalf("summaries wrong: %+v", items)
	}
	none, err := r.quizzes.ListByLesson(ctx, "00000000-0000-4000-8000-000000000000")
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("unknown lesson = %v, %v; want an empty non-nil slice", none, err)
	}
}

func TestFailStalePending(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	lesson := r.lesson(t, "Lección")
	p1, p2 := r.pending(t, lesson.ID), r.pending(t, lesson.ID)
	ready := r.pending(t, lesson.ID)
	failed := r.pending(t, lesson.ID)
	if err := r.quizzes.MarkReady(ctx, ready.ID, "m", questions(3)); err != nil {
		t.Fatal(err)
	}
	if err := r.quizzes.MarkFailed(ctx, failed.ID, "otro motivo"); err != nil {
		t.Fatal(err)
	}

	n, err := r.quizzes.FailStalePending(ctx, "La generación se interrumpió.")
	if err != nil || n != 2 {
		t.Fatalf("FailStalePending = %d, %v; want 2", n, err)
	}
	for _, id := range []string{p1.ID, p2.ID} {
		got, _ := r.quizzes.Get(ctx, id)
		if got.Status != domain.StatusFailed || got.Error != "La generación se interrumpió." {
			t.Errorf("quiz %s = %s/%q", id, got.Status, got.Error)
		}
	}
	if got, _ := r.quizzes.Get(ctx, ready.ID); got.Status != domain.StatusReady || len(got.Questions) != 3 {
		t.Errorf("ready quiz was touched: %+v", got)
	}
	if got, _ := r.quizzes.Get(ctx, failed.ID); got.Error != "otro motivo" {
		t.Errorf("failed quiz error was overwritten: %q", got.Error)
	}
	if n, err := r.quizzes.FailStalePending(ctx, "x"); err != nil || n != 0 {
		t.Errorf("second run = %d, %v; want 0 (idempotent restarts)", n, err)
	}
}

func TestAttemptCreateStoresAnswers(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	q := r.pending(t, r.lesson(t, "Lección").ID)
	if err := r.quizzes.MarkReady(ctx, q.ID, "m", questions(3)); err != nil {
		t.Fatal(err)
	}
	quiz, _ := r.quizzes.Get(ctx, q.ID)

	graded, err := domain.GradeAttempt(quiz, []domain.Answer{
		{QuestionID: quiz.Questions[0].ID, SelectedIndex: quiz.Questions[0].CorrectIndex},
		{QuestionID: quiz.Questions[1].ID, SelectedIndex: (quiz.Questions[1].CorrectIndex + 1) % 4},
		{QuestionID: quiz.Questions[2].ID, SelectedIndex: quiz.Questions[2].CorrectIndex},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := r.attempts.Create(ctx, graded)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.CreatedAt.IsZero() || saved.Score != 2 || saved.Total != 3 || len(saved.Results) != 3 {
		t.Fatalf("saved = %+v; Create must keep the graded data and add id/time", saved)
	}

	var score, total, answers int
	if err := r.pool.QueryRow(ctx, `SELECT score, total, (SELECT count(*) FROM attempt_answers WHERE attempt_id = a.id)
		FROM attempts a WHERE a.id = $1`, saved.ID).Scan(&score, &total, &answers); err != nil {
		t.Fatal(err)
	}
	if score != 2 || total != 3 || answers != 3 {
		t.Fatalf("stored score/total/answers = %d/%d/%d, want 2/3/3", score, total, answers)
	}
	var selected int
	if err := r.pool.QueryRow(ctx, `SELECT selected_index FROM attempt_answers WHERE attempt_id = $1 AND question_id = $2`,
		saved.ID, quiz.Questions[1].ID).Scan(&selected); err != nil || selected != (quiz.Questions[1].CorrectIndex+1)%4 {
		t.Fatalf("selected_index of question 1 = %d, err %v", selected, err)
	}

	graded.QuizID = "00000000-0000-4000-8000-000000000000"
	if _, err := r.attempts.Create(ctx, graded); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("attempt on a missing quiz err = %v, want ErrNotFound", err)
	}
	var attempts int
	_ = r.pool.QueryRow(ctx, `SELECT count(*) FROM attempts`).Scan(&attempts)
	if attempts != 1 {
		t.Fatalf("attempts stored = %d, want 1", attempts)
	}
}

func TestSeedRunsAgainstRealDatabase(t *testing.T) {
	r := newRepos(t)
	ctx := context.Background()
	if n, err := seed.Run(ctx, r.lessons); err != nil || n != 3 {
		t.Fatalf("first seed = %d, %v; want 3", n, err)
	}
	if n, err := seed.Run(ctx, r.lessons); err != nil || n != 0 {
		t.Fatalf("second seed = %d, %v; want 0", n, err)
	}
	items, total, err := r.lessons.List(ctx, 10, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("lessons = %d (total %d), err %v", len(items), total, err)
	}
}
