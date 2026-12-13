package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MinTitleLen   = 3
	MaxTitleLen   = 120
	MinContentLen = 50
	MaxContentLen = 8000
)

// Lesson is a piece of study material a quiz is generated from.
type Lesson struct {
	ID        string
	Title     string
	Content   string
	CreatedAt time.Time
}

// LessonSummary is the list view of a lesson.
type LessonSummary struct {
	ID        string
	Title     string
	CreatedAt time.Time
	QuizCount int
}

// NewLesson trims and validates user input. Lengths are counted in characters
// (runes), not bytes, so accented Spanish text is not penalised.
func NewLesson(title, content string) (Lesson, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	errs := fieldErrors{}
	if n := utf8.RuneCountInString(title); n < MinTitleLen || n > MaxTitleLen {
		errs.add("title", "El título debe tener entre 3 y 120 caracteres.")
	}
	if n := utf8.RuneCountInString(content); n < MinContentLen || n > MaxContentLen {
		errs.add("content", "El contenido debe tener entre 50 y 8000 caracteres.")
	}
	if err := errs.err(); err != nil {
		return Lesson{}, err
	}
	return Lesson{Title: title, Content: content}, nil
}
