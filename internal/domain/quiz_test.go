package domain_test

import (
	"strings"
	"testing"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

func TestNewQuestion(t *testing.T) {
	good := []string{"uno", "dos", "tres", "cuatro"}
	tests := []struct {
		name    string
		prompt  string
		options []string
		correct int
		expl    string
		want    string // field expected in the error; empty means valid
	}{
		{"valid", "¿Cuál?", good, 2, "Porque sí.", ""},
		{"valid last index", "¿Cuál?", good, 3, "Porque sí.", ""},
		{"empty prompt", "   ", good, 0, "x", "prompt"},
		{"empty explanation", "¿?", good, 0, "  ", "explanation"},
		{"three options", "¿?", good[:3], 0, "x", "options"},
		{"five options", "¿?", append(append([]string{}, good...), "cinco"), 0, "x", "options"},
		{"nil options", "¿?", nil, 0, "x", "options"},
		{"blank option", "¿?", []string{"uno", " ", "tres", "cuatro"}, 0, "x", "options[1]"},
		{"duplicate exact", "¿?", []string{"uno", "dos", "uno", "cuatro"}, 0, "x", "options[2]"},
		{"duplicate ignoring case", "¿?", []string{"Uno", "dos", "tres", "UNO"}, 0, "x", "options[3]"},
		{"duplicate ignoring surrounding space", "¿?", []string{"uno", "dos", "tres", "  Dos "}, 0, "x", "options[3]"},
		{"duplicate accented case", "¿?", []string{"Árbol", "dos", "tres", "árbol"}, 0, "x", "options[3]"},
		{"negative correct index", "¿?", good, -1, "x", "correct_index"},
		{"correct index 4", "¿?", good, 4, "x", "correct_index"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := domain.NewQuestion(tt.prompt, tt.options, tt.correct, tt.expl)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			f := fieldsOf(t, err)
			if f[tt.want] == "" {
				t.Fatalf("want error on %q, got %v", tt.want, f)
			}
			if q.Prompt != "" || q.Options != nil {
				t.Fatalf("an invalid question must not be returned, got %+v", q)
			}
		})
	}
}

func TestNewQuestionTrimsText(t *testing.T) {
	q, err := domain.NewQuestion("  ¿Cuál? ", []string{" a ", "b", "c", "d"}, 0, "  Porque. ")
	if err != nil {
		t.Fatal(err)
	}
	if q.Prompt != "¿Cuál?" || q.Options[0] != "a" || q.Explanation != "Porque." {
		t.Fatalf("text not trimmed: %+v", q)
	}
	if strings.Contains(strings.Join(q.Options, ""), " ") {
		t.Fatalf("options not trimmed: %q", q.Options)
	}
}
