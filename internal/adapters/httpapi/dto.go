package httpapi

import (
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// formatTime renders RFC 3339 in UTC with millisecond precision.
func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

type lessonDTO struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type lessonSummaryDTO struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	QuizCount int    `json:"quiz_count"`
}

type lessonListDTO struct {
	Items []lessonSummaryDTO `json:"items"`
	Total int                `json:"total"`
}

type quizSummaryDTO struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Model         string `json:"model"`
	QuestionCount int    `json:"question_count"`
	CreatedAt     string `json:"created_at"`
}

type quizListDTO struct {
	Items []quizSummaryDTO `json:"items"`
}

// questionDTO is what a learner may see before answering. It deliberately has
// no correct_index and no explanation.
type questionDTO struct {
	ID       string   `json:"id"`
	Position int      `json:"position"`
	Prompt   string   `json:"prompt"`
	Options  []string `json:"options"`
}

type quizDTO struct {
	ID                 string        `json:"id"`
	LessonID           string        `json:"lesson_id"`
	Status             string        `json:"status"`
	Error              *string       `json:"error"`
	Model              string        `json:"model"`
	RequestedQuestions int           `json:"requested_questions"`
	CreatedAt          string        `json:"created_at"`
	Questions          []questionDTO `json:"questions"`
}

type resultDTO struct {
	QuestionID    string `json:"question_id"`
	Prompt        string `json:"prompt"`
	SelectedIndex int    `json:"selected_index"`
	CorrectIndex  int    `json:"correct_index"`
	IsCorrect     bool   `json:"is_correct"`
	Explanation   string `json:"explanation"`
}

type attemptDTO struct {
	ID        string      `json:"id"`
	QuizID    string      `json:"quiz_id"`
	Score     int         `json:"score"`
	Total     int         `json:"total"`
	CreatedAt string      `json:"created_at"`
	Results   []resultDTO `json:"results"`
}

func toLessonDTO(l domain.Lesson) lessonDTO {
	return lessonDTO{ID: l.ID, Title: l.Title, Content: l.Content, CreatedAt: formatTime(l.CreatedAt)}
}

func toLessonListDTO(items []domain.LessonSummary, total int) lessonListDTO {
	out := lessonListDTO{Items: make([]lessonSummaryDTO, 0, len(items)), Total: total}
	for _, s := range items {
		out.Items = append(out.Items, lessonSummaryDTO{ID: s.ID, Title: s.Title, CreatedAt: formatTime(s.CreatedAt), QuizCount: s.QuizCount})
	}
	return out
}

func toQuizListDTO(items []domain.QuizSummary) quizListDTO {
	out := quizListDTO{Items: make([]quizSummaryDTO, 0, len(items))}
	for _, s := range items {
		out.Items = append(out.Items, quizSummaryDTO{
			ID: s.ID, Status: string(s.Status), Model: s.Model, QuestionCount: s.QuestionCount, CreatedAt: formatTime(s.CreatedAt),
		})
	}
	return out
}

func toQuizDTO(q domain.Quiz) quizDTO {
	out := quizDTO{
		ID: q.ID, LessonID: q.LessonID, Status: string(q.Status), Model: q.Model,
		RequestedQuestions: q.RequestedQuestions, CreatedAt: formatTime(q.CreatedAt),
		Questions: make([]questionDTO, 0, len(q.Questions)),
	}
	if q.Status == domain.StatusFailed {
		msg := q.Error
		out.Error = &msg
	}
	for _, qu := range q.Questions {
		out.Questions = append(out.Questions, questionDTO{ID: qu.ID, Position: qu.Position, Prompt: qu.Prompt, Options: qu.Options})
	}
	return out
}

func toAttemptDTO(a domain.Attempt) attemptDTO {
	out := attemptDTO{
		ID: a.ID, QuizID: a.QuizID, Score: a.Score, Total: a.Total, CreatedAt: formatTime(a.CreatedAt),
		Results: make([]resultDTO, 0, len(a.Results)),
	}
	for _, r := range a.Results {
		out.Results = append(out.Results, resultDTO{
			QuestionID: r.QuestionID, Prompt: r.Prompt, SelectedIndex: r.SelectedIndex,
			CorrectIndex: r.CorrectIndex, IsCorrect: r.IsCorrect, Explanation: r.Explanation,
		})
	}
	return out
}
