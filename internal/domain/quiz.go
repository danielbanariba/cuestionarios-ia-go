package domain

import (
	"fmt"
	"strings"
	"time"
)

const (
	MinQuestions     = 3
	MaxQuestions     = 10
	DefaultQuestions = 5
	OptionsPerQ      = 4
)

// QuizStatus is the lifecycle state of a quiz.
type QuizStatus string

const (
	StatusPending QuizStatus = "pending"
	StatusReady   QuizStatus = "ready"
	StatusFailed  QuizStatus = "failed"
)

// Quiz is a set of multiple-choice questions generated from a lesson.
type Quiz struct {
	ID                 string
	LessonID           string
	Status             QuizStatus
	Error              string // only meaningful when Status is failed
	Model              string // model that generated it; empty until ready
	RequestedQuestions int
	CreatedAt          time.Time
	Questions          []Question
}

// QuizSummary is the list view of a quiz.
type QuizSummary struct {
	ID            string
	Status        QuizStatus
	Model         string
	QuestionCount int
	CreatedAt     time.Time
}

// Question is one multiple-choice question. CorrectIndex and Explanation are
// answer material and must never be sent to a learner before they answer.
type Question struct {
	ID           string
	Position     int
	Prompt       string
	Options      []string
	CorrectIndex int
	Explanation  string
}

// ValidateNumQuestions checks the requested quiz size.
func ValidateNumQuestions(n int) error {
	if n < MinQuestions || n > MaxQuestions {
		return &ValidationError{Fields: map[string]string{
			"num_questions": "El número de preguntas debe estar entre 3 y 10.",
		}}
	}
	return nil
}

// NewQuestion trims text fields and validates the question. LLM output is
// untrusted, so every generated question goes through here.
func NewQuestion(prompt string, options []string, correctIndex int, explanation string) (Question, error) {
	q := Question{
		Prompt:       strings.TrimSpace(prompt),
		Options:      make([]string, len(options)),
		CorrectIndex: correctIndex,
		Explanation:  strings.TrimSpace(explanation),
	}
	for i, o := range options {
		q.Options[i] = strings.TrimSpace(o)
	}
	if err := q.Validate(); err != nil {
		return Question{}, err
	}
	return q, nil
}

// Validate checks the question invariants: non-empty prompt and explanation,
// exactly four non-empty options that are distinct ignoring case, and a
// correct index inside the options.
func (q Question) Validate() error {
	errs := fieldErrors{}
	if strings.TrimSpace(q.Prompt) == "" {
		errs.add("prompt", "El enunciado de la pregunta no puede estar vacío.")
	}
	if strings.TrimSpace(q.Explanation) == "" {
		errs.add("explanation", "La explicación no puede estar vacía.")
	}
	if len(q.Options) != OptionsPerQ {
		errs.add("options", "La pregunta debe tener exactamente 4 opciones.")
	} else {
		seen := make(map[string]struct{}, OptionsPerQ)
		for i, o := range q.Options {
			norm := strings.ToLower(strings.TrimSpace(o))
			field := fmt.Sprintf("options[%d]", i)
			if norm == "" {
				errs.add(field, "La opción no puede estar vacía.")
				continue
			}
			if _, dup := seen[norm]; dup {
				errs.add(field, "Las opciones deben ser distintas entre sí.")
				continue
			}
			seen[norm] = struct{}{}
		}
	}
	if q.CorrectIndex < 0 || q.CorrectIndex >= OptionsPerQ {
		errs.add("correct_index", "El índice de la respuesta correcta debe estar entre 0 y 3.")
	}
	return errs.err()
}
