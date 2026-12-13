package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

func fieldsOf(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want *ValidationError, got %T: %v", err, err)
	}
	return ve.Fields
}

func TestNewLesson(t *testing.T) {
	content50 := strings.Repeat("a", 50)
	tests := []struct {
		name       string
		title      string
		content    string
		wantFields []string // sorted; empty means valid
	}{
		{"valid minimum", "abc", content50, nil},
		{"valid maximum", strings.Repeat("t", 120), strings.Repeat("c", 8000), nil},
		{"title too short after trim", "  ab  ", content50, []string{"title"}},
		{"title too long", strings.Repeat("t", 121), content50, []string{"title"}},
		{"content too short after trim", "abc", " " + strings.Repeat("a", 49) + " ", []string{"content"}},
		{"content too long", "abc", strings.Repeat("c", 8001), []string{"content"}},
		{"both invalid reported together", "", "", []string{"content", "title"}},
		// 120 accented characters are 240 bytes: lengths must be counted in runes.
		{"accented title counted in runes", strings.Repeat("é", 120), content50, nil},
		{"accented content counted in runes", "abc", strings.Repeat("ñ", 50), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, err := domain.NewLesson(tt.title, tt.content)
			if len(tt.wantFields) == 0 {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if l.Title != strings.TrimSpace(tt.title) || l.Content != strings.TrimSpace(tt.content) {
					t.Fatalf("lesson fields must be trimmed, got %q / %d chars", l.Title, len(l.Content))
				}
				return
			}
			f := fieldsOf(t, err)
			if len(f) != len(tt.wantFields) {
				t.Fatalf("fields = %v, want %v", f, tt.wantFields)
			}
			for _, w := range tt.wantFields {
				if f[w] == "" {
					t.Fatalf("missing field %q in %v", w, f)
				}
			}
		})
	}
}

func TestValidateNumQuestions(t *testing.T) {
	for n := -1; n <= 12; n++ {
		err := domain.ValidateNumQuestions(n)
		valid := n >= 3 && n <= 10
		if valid && err != nil {
			t.Errorf("n=%d: unexpected error %v", n, err)
		}
		if !valid {
			if f := fieldsOf(t, err); f["num_questions"] == "" {
				t.Errorf("n=%d: want num_questions field error, got %v", n, f)
			}
		}
	}
}
