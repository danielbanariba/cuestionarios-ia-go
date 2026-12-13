package domain_test

import (
	"errors"
	"testing"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

func readyQuiz() domain.Quiz {
	return domain.Quiz{
		ID:     "quiz-1",
		Status: domain.StatusReady,
		Questions: []domain.Question{
			{ID: "q0", Position: 0, Prompt: "p0", Options: []string{"a", "b", "c", "d"}, CorrectIndex: 1, Explanation: "e0"},
			{ID: "q1", Position: 1, Prompt: "p1", Options: []string{"a", "b", "c", "d"}, CorrectIndex: 3, Explanation: "e1"},
			{ID: "q2", Position: 2, Prompt: "p2", Options: []string{"a", "b", "c", "d"}, CorrectIndex: 0, Explanation: "e2"},
		},
	}
}

func TestGradeAttemptScoring(t *testing.T) {
	tests := []struct {
		name      string
		selected  [3]int
		wantScore int
	}{
		{"all correct", [3]int{1, 3, 0}, 3},
		{"none correct", [3]int{0, 0, 1}, 0},
		{"some correct", [3]int{1, 0, 0}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := readyQuiz()
			answers := []domain.Answer{
				{QuestionID: "q0", SelectedIndex: tt.selected[0]},
				{QuestionID: "q1", SelectedIndex: tt.selected[1]},
				{QuestionID: "q2", SelectedIndex: tt.selected[2]},
			}
			a, err := domain.GradeAttempt(q, answers)
			if err != nil {
				t.Fatal(err)
			}
			if a.Score != tt.wantScore || a.Total != 3 || a.QuizID != "quiz-1" {
				t.Fatalf("score/total/quiz = %d/%d/%s, want %d/3/quiz-1", a.Score, a.Total, a.QuizID, tt.wantScore)
			}
			correct := 0
			for _, r := range a.Results {
				if r.IsCorrect {
					correct++
				}
				if r.IsCorrect != (r.SelectedIndex == r.CorrectIndex) {
					t.Fatalf("IsCorrect inconsistent with indexes: %+v", r)
				}
			}
			if correct != a.Score {
				t.Fatalf("results mark %d correct but score is %d", correct, a.Score)
			}
		})
	}
}

func TestGradeAttemptResultsFollowQuestionOrder(t *testing.T) {
	// Answers arrive shuffled; the results (and stored answers) must follow the quiz order
	// and carry the right prompt, correct index and explanation for each question.
	a, err := domain.GradeAttempt(readyQuiz(), []domain.Answer{
		{QuestionID: "q2", SelectedIndex: 0},
		{QuestionID: "q0", SelectedIndex: 2},
		{QuestionID: "q1", SelectedIndex: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"q0", "q1", "q2"}
	for i, r := range a.Results {
		if r.QuestionID != wantIDs[i] || a.Answers[i].QuestionID != wantIDs[i] {
			t.Fatalf("position %d: result %s, answer %s, want %s", i, r.QuestionID, a.Answers[i].QuestionID, wantIDs[i])
		}
	}
	r0 := a.Results[0]
	if r0.Prompt != "p0" || r0.CorrectIndex != 1 || r0.Explanation != "e0" || r0.SelectedIndex != 2 || r0.IsCorrect {
		t.Fatalf("result for q0 is wrong: %+v", r0)
	}
	if a.Score != 2 {
		t.Fatalf("score = %d, want 2", a.Score)
	}
}

func TestGradeAttemptValidation(t *testing.T) {
	tests := []struct {
		name      string
		answers   []domain.Answer
		wantField string
	}{
		{"no answers", nil, "answers"},
		{"missing one question", []domain.Answer{ans("q0", 0), ans("q1", 0)}, "answers"},
		{"duplicate question", []domain.Answer{ans("q0", 0), ans("q0", 1), ans("q1", 0), ans("q2", 0)}, "answers[1].question_id"},
		{"duplicate hides a missing question", []domain.Answer{ans("q0", 0), ans("q0", 0), ans("q1", 0)}, "answers[1].question_id"},
		{"unknown question", []domain.Answer{ans("q0", 0), ans("q1", 0), ans("zzz", 0)}, "answers[2].question_id"},
		{"index too high", []domain.Answer{ans("q0", 4), ans("q1", 0), ans("q2", 0)}, "answers[0].selected_index"},
		{"index negative", []domain.Answer{ans("q0", 0), ans("q1", -1), ans("q2", 0)}, "answers[1].selected_index"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.GradeAttempt(readyQuiz(), tt.answers)
			if f := fieldsOf(t, err); f[tt.wantField] == "" {
				t.Fatalf("want error on %q, got %v", tt.wantField, f)
			}
		})
	}
}

func TestGradeAttemptRequiresReadyQuiz(t *testing.T) {
	for _, st := range []domain.QuizStatus{domain.StatusPending, domain.StatusFailed} {
		q := readyQuiz()
		q.Status = st
		_, err := domain.GradeAttempt(q, []domain.Answer{ans("q0", 0), ans("q1", 0), ans("q2", 0)})
		if !errors.Is(err, domain.ErrQuizNotReady) || !errors.Is(err, domain.ErrConflict) {
			t.Errorf("status %s: err = %v, want ErrQuizNotReady (a conflict)", st, err)
		}
	}
}

func ans(id string, idx int) domain.Answer {
	return domain.Answer{QuestionID: id, SelectedIndex: idx}
}
