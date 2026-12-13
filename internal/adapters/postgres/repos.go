package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

const foreignKeyViolation = "23503"

// normalizeID returns the canonical form of a UUID, or ErrNotFound when s cannot
// be one: an id that is not a UUID cannot exist, so lookups report "not found".
func normalizeID(s string) (string, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return "", domain.ErrNotFound
	}
	return u.String(), nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation
}

// LessonRepo implements app.LessonRepository.
type LessonRepo struct{ pool *pgxpool.Pool }

// NewLessonRepo returns a lesson repository on pool.
func NewLessonRepo(pool *pgxpool.Pool) *LessonRepo { return &LessonRepo{pool: pool} }

// Create stores the lesson and returns it with its id and creation time.
func (r *LessonRepo) Create(ctx context.Context, l domain.Lesson) (domain.Lesson, error) {
	err := r.pool.QueryRow(ctx,
		`INSERT INTO lessons (title, content) VALUES ($1, $2) RETURNING id::text, created_at`,
		l.Title, l.Content).Scan(&l.ID, &l.CreatedAt)
	if err != nil {
		return domain.Lesson{}, fmt.Errorf("insert lesson: %w", err)
	}
	l.CreatedAt = l.CreatedAt.UTC()
	return l, nil
}

// Get returns a lesson or domain.ErrNotFound.
func (r *LessonRepo) Get(ctx context.Context, id string) (domain.Lesson, error) {
	id, err := normalizeID(id)
	if err != nil {
		return domain.Lesson{}, err
	}
	var l domain.Lesson
	err = r.pool.QueryRow(ctx,
		`SELECT id::text, title, content, created_at FROM lessons WHERE id = $1`, id).
		Scan(&l.ID, &l.Title, &l.Content, &l.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Lesson{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Lesson{}, fmt.Errorf("select lesson: %w", err)
	}
	l.CreatedAt = l.CreatedAt.UTC()
	return l, nil
}

// List returns lessons newest first with the number of quizzes of each, plus the total.
func (r *LessonRepo) List(ctx context.Context, limit, offset int) ([]domain.LessonSummary, int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT l.id::text, l.title, l.created_at, count(q.id)
		FROM lessons l
		LEFT JOIN quizzes q ON q.lesson_id = l.id
		GROUP BY l.id
		ORDER BY l.created_at DESC, l.id
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list lessons: %w", err)
	}
	defer rows.Close()
	items := []domain.LessonSummary{}
	for rows.Next() {
		var s domain.LessonSummary
		if err := rows.Scan(&s.ID, &s.Title, &s.CreatedAt, &s.QuizCount); err != nil {
			return nil, 0, fmt.Errorf("scan lesson summary: %w", err)
		}
		s.CreatedAt = s.CreatedAt.UTC()
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list lessons: %w", err)
	}
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM lessons`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count lessons: %w", err)
	}
	return items, total, nil
}

// QuizRepo implements app.QuizRepository.
type QuizRepo struct{ pool *pgxpool.Pool }

// NewQuizRepo returns a quiz repository on pool.
func NewQuizRepo(pool *pgxpool.Pool) *QuizRepo { return &QuizRepo{pool: pool} }

// CreatePending stores a pending quiz for an existing lesson.
func (r *QuizRepo) CreatePending(ctx context.Context, lessonID string, requested int) (domain.Quiz, error) {
	lessonID, err := normalizeID(lessonID)
	if err != nil {
		return domain.Quiz{}, err
	}
	q := domain.Quiz{LessonID: lessonID, Status: domain.StatusPending, RequestedQuestions: requested}
	err = r.pool.QueryRow(ctx,
		`INSERT INTO quizzes (lesson_id, status, requested_questions) VALUES ($1, 'pending', $2)
		 RETURNING id::text, created_at`, lessonID, requested).Scan(&q.ID, &q.CreatedAt)
	if isForeignKeyViolation(err) {
		return domain.Quiz{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Quiz{}, fmt.Errorf("insert quiz: %w", err)
	}
	q.CreatedAt = q.CreatedAt.UTC()
	return q, nil
}

// Get returns the quiz with its questions ordered by position. A single
// statement reads quiz and questions, so a concurrent MarkReady cannot yield a
// half-updated view.
func (r *QuizRepo) Get(ctx context.Context, id string) (domain.Quiz, error) {
	id, err := normalizeID(id)
	if err != nil {
		return domain.Quiz{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT z.id::text, z.lesson_id::text, z.status, coalesce(z.error, ''), z.model,
		       z.requested_questions, z.created_at,
		       q.id::text, q.position, q.prompt, q.options, q.correct_index, q.explanation
		FROM quizzes z
		LEFT JOIN questions q ON q.quiz_id = z.id
		WHERE z.id = $1
		ORDER BY q.position`, id)
	if err != nil {
		return domain.Quiz{}, fmt.Errorf("select quiz: %w", err)
	}
	defer rows.Close()

	var quiz domain.Quiz
	found := false
	for rows.Next() {
		var (
			status  string
			qID     *string
			qPos    *int
			qPrompt *string
			qOpts   []string
			qCorr   *int
			qExpl   *string
		)
		if err := rows.Scan(&quiz.ID, &quiz.LessonID, &status, &quiz.Error, &quiz.Model,
			&quiz.RequestedQuestions, &quiz.CreatedAt, &qID, &qPos, &qPrompt, &qOpts, &qCorr, &qExpl); err != nil {
			return domain.Quiz{}, fmt.Errorf("scan quiz: %w", err)
		}
		found = true
		quiz.Status = domain.QuizStatus(status)
		if qID != nil {
			quiz.Questions = append(quiz.Questions, domain.Question{
				ID: *qID, Position: *qPos, Prompt: *qPrompt, Options: qOpts, CorrectIndex: *qCorr, Explanation: *qExpl,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return domain.Quiz{}, fmt.Errorf("select quiz: %w", err)
	}
	if !found {
		return domain.Quiz{}, domain.ErrNotFound
	}
	quiz.CreatedAt = quiz.CreatedAt.UTC()
	return quiz, nil
}

// ListByLesson returns the quiz summaries of a lesson, newest first.
func (r *QuizRepo) ListByLesson(ctx context.Context, lessonID string) ([]domain.QuizSummary, error) {
	lessonID, err := normalizeID(lessonID)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT z.id::text, z.status, z.model,
		       (SELECT count(*) FROM questions q WHERE q.quiz_id = z.id), z.created_at
		FROM quizzes z
		WHERE z.lesson_id = $1
		ORDER BY z.created_at DESC, z.id DESC`, lessonID)
	if err != nil {
		return nil, fmt.Errorf("list quizzes: %w", err)
	}
	defer rows.Close()
	items := []domain.QuizSummary{}
	for rows.Next() {
		var s domain.QuizSummary
		var status string
		if err := rows.Scan(&s.ID, &status, &s.Model, &s.QuestionCount, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan quiz summary: %w", err)
		}
		s.Status = domain.QuizStatus(status)
		s.CreatedAt = s.CreatedAt.UTC()
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list quizzes: %w", err)
	}
	return items, nil
}

// MarkReady atomically moves a pending quiz to ready and stores its questions,
// numbered by their index in the slice. A quiz that is not pending yields
// domain.ErrConflict and nothing is written.
func (r *QuizRepo) MarkReady(ctx context.Context, id, model string, questions []domain.Question) error {
	id, err := normalizeID(id)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE quizzes SET status = 'ready', model = $2, error = NULL WHERE id = $1 AND status = 'pending'`,
			id, model)
		if err != nil {
			return fmt.Errorf("mark quiz ready: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return r.notPendingError(ctx, tx, id)
		}
		for i, q := range questions {
			if _, err := tx.Exec(ctx,
				`INSERT INTO questions (quiz_id, position, prompt, options, correct_index, explanation)
				 VALUES ($1, $2, $3, $4, $5, $6)`,
				id, i, q.Prompt, q.Options, q.CorrectIndex, q.Explanation); err != nil {
				return fmt.Errorf("insert question %d: %w", i, err)
			}
		}
		return nil
	})
}

// MarkFailed moves a pending quiz to failed with a user-facing message.
func (r *QuizRepo) MarkFailed(ctx context.Context, id, message string) error {
	id, err := normalizeID(id)
	if err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx,
		`UPDATE quizzes SET status = 'failed', error = $2 WHERE id = $1 AND status = 'pending'`, id, message)
	if err != nil {
		return fmt.Errorf("mark quiz failed: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return r.notPendingError(ctx, r.pool, id)
	}
	return nil
}

// FailStalePending marks every pending quiz as failed and returns how many.
func (r *QuizRepo) FailStalePending(ctx context.Context, message string) (int64, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE quizzes SET status = 'failed', error = $1 WHERE status = 'pending'`, message)
	if err != nil {
		return 0, fmt.Errorf("fail stale pending quizzes: %w", err)
	}
	return tag.RowsAffected(), nil
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// notPendingError explains why an UPDATE ... WHERE status = 'pending' changed nothing.
func (r *QuizRepo) notPendingError(ctx context.Context, q queryRower, id string) error {
	var status string
	err := q.QueryRow(ctx, `SELECT status FROM quizzes WHERE id = $1`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check quiz status: %w", err)
	}
	return fmt.Errorf("%w: quiz is %s, not pending", domain.ErrConflict, status)
}

// AttemptRepo implements app.AttemptRepository.
type AttemptRepo struct{ pool *pgxpool.Pool }

// NewAttemptRepo returns an attempt repository on pool.
func NewAttemptRepo(pool *pgxpool.Pool) *AttemptRepo { return &AttemptRepo{pool: pool} }

// Create stores the attempt and its answers atomically.
func (r *AttemptRepo) Create(ctx context.Context, a domain.Attempt) (domain.Attempt, error) {
	quizID, err := normalizeID(a.QuizID)
	if err != nil {
		return domain.Attempt{}, err
	}
	questionIDs := make([]string, len(a.Answers))
	selected := make([]int32, len(a.Answers))
	for i, ans := range a.Answers {
		questionIDs[i] = ans.QuestionID
		selected[i] = int32(ans.SelectedIndex)
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO attempts (quiz_id, score, total) VALUES ($1, $2, $3) RETURNING id::text, created_at`,
			quizID, a.Score, a.Total).Scan(&a.ID, &a.CreatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO attempt_answers (attempt_id, question_id, selected_index)
			SELECT $1::uuid, t.question_id::uuid, t.selected_index
			FROM unnest($2::text[], $3::int[]) AS t(question_id, selected_index)`,
			a.ID, questionIDs, selected)
		return err
	})
	if isForeignKeyViolation(err) {
		return domain.Attempt{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Attempt{}, fmt.Errorf("insert attempt: %w", err)
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, nil
}
