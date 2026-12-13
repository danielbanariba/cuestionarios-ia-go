package domain

import (
	"fmt"
	"time"
)

// Answer is a learner's selection for one question.
type Answer struct {
	QuestionID    string
	SelectedIndex int
}

// AnswerResult is the graded form of an Answer.
type AnswerResult struct {
	QuestionID    string
	Prompt        string
	SelectedIndex int
	CorrectIndex  int
	IsCorrect     bool
	Explanation   string
}

// Attempt is one graded submission of a quiz.
type Attempt struct {
	ID        string
	QuizID    string
	Answers   []Answer
	Score     int
	Total     int
	CreatedAt time.Time
	Results   []AnswerResult // in question position order
}

// GradeAttempt validates answers against a quiz and scores them.
//
// Rules: the quiz must be ready; every question is answered exactly once;
// no answer refers to an unknown question; selected indexes are within 0..3.
// Results follow the quiz's question order regardless of the answers' order.
func GradeAttempt(quiz Quiz, answers []Answer) (Attempt, error) {
	if quiz.Status != StatusReady {
		return Attempt{}, ErrQuizNotReady
	}
	byQuestion := make(map[string]Answer, len(answers))
	known := make(map[string]struct{}, len(quiz.Questions))
	for _, q := range quiz.Questions {
		known[q.ID] = struct{}{}
	}
	errs := fieldErrors{}
	for i, a := range answers {
		if _, ok := known[a.QuestionID]; !ok {
			errs.add(fmt.Sprintf("answers[%d].question_id", i), "La pregunta no pertenece a este cuestionario.")
			continue
		}
		if _, dup := byQuestion[a.QuestionID]; dup {
			errs.add(fmt.Sprintf("answers[%d].question_id", i), "La pregunta está respondida más de una vez.")
			continue
		}
		if a.SelectedIndex < 0 || a.SelectedIndex >= OptionsPerQ {
			errs.add(fmt.Sprintf("answers[%d].selected_index", i), "La opción seleccionada debe estar entre 0 y 3.")
			continue
		}
		byQuestion[a.QuestionID] = a
	}
	if len(errs) == 0 && len(byQuestion) != len(quiz.Questions) {
		errs.add("answers", fmt.Sprintf("Debes responder las %d preguntas del cuestionario.", len(quiz.Questions)))
	}
	if err := errs.err(); err != nil {
		return Attempt{}, err
	}

	attempt := Attempt{
		QuizID:  quiz.ID,
		Total:   len(quiz.Questions),
		Answers: make([]Answer, 0, len(quiz.Questions)),
		Results: make([]AnswerResult, 0, len(quiz.Questions)),
	}
	for _, q := range quiz.Questions {
		a := byQuestion[q.ID]
		ok := a.SelectedIndex == q.CorrectIndex
		if ok {
			attempt.Score++
		}
		attempt.Answers = append(attempt.Answers, a)
		attempt.Results = append(attempt.Results, AnswerResult{
			QuestionID:    q.ID,
			Prompt:        q.Prompt,
			SelectedIndex: a.SelectedIndex,
			CorrectIndex:  q.CorrectIndex,
			IsCorrect:     ok,
			Explanation:   q.Explanation,
		})
	}
	return attempt, nil
}
