package fake_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/fake"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

func TestOutputAlwaysPassesDomainValidation(t *testing.T) {
	lessons := map[string]string{
		"normal":            "Las goroutines son funciones ligeras. Los canales comunican goroutines. Select espera varios canales a la vez.",
		"single sentence":   "Una sola oración sin punto final pero suficientemente larga para ser una lección",
		"repeated words":    strings.Repeat("aaaa aaaa aaaa ", 10),
		"short words only":  "es un de la en el y a o u " + strings.Repeat("es un ", 10),
		"no sentences":      "...!!! ???",
		"accents and case":  "Árbol árbol ÁRBOL. Índices ÍNDICES índices. Ñandú ñandú.",
		"two words":         "alfa beta",
		"newline separated": "primera linea con contenido\nsegunda linea con contenido\ntercera linea con contenido",
	}
	g := fake.New()
	for name, content := range lessons {
		for n := 3; n <= 10; n++ {
			out, err := g.Generate(context.Background(), app.GenerateInput{LessonTitle: "Título", LessonContent: content, NumQuestions: n})
			if err != nil {
				t.Fatalf("%s n=%d: %v", name, n, err)
			}
			if len(out.Questions) != n {
				t.Fatalf("%s: got %d questions, want %d", name, len(out.Questions), n)
			}
			for i, q := range out.Questions {
				if _, err := domain.NewQuestion(q.Prompt, q.Options, q.CorrectIndex, q.Explanation); err != nil {
					t.Fatalf("%s n=%d question %d invalid: %v\n%+v", name, n, i, err, q)
				}
			}
		}
	}
}

func TestDeterministic(t *testing.T) {
	in := app.GenerateInput{LessonTitle: "T", LessonContent: "Los canales comunican goroutines entre sí. Select espera varios canales.", NumQuestions: 6}
	a, _ := fake.New().Generate(context.Background(), in)
	b, _ := fake.New().Generate(context.Background(), in)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same input produced different output")
	}
}

func TestQuestionsAreBuiltFromTheLesson(t *testing.T) {
	in := app.GenerateInput{LessonTitle: "T", LessonContent: "Las goroutines son funciones ligeras que se ejecutan de forma concurrente.", NumQuestions: 3}
	out, _ := fake.New().Generate(context.Background(), in)
	q := out.Questions[0]
	if !strings.Contains(in.LessonContent, strings.Trim(q.Options[q.CorrectIndex], " ")) {
		t.Fatalf("the correct option %q does not come from the lesson", q.Options[q.CorrectIndex])
	}
	if !strings.Contains(q.Explanation, "goroutines") {
		t.Fatalf("explanation should quote the lesson: %q", q.Explanation)
	}
	if out.Questions[0].CorrectIndex == out.Questions[1].CorrectIndex {
		t.Fatal("the correct position should vary between questions")
	}
}

func TestRejectsBadInputAndCancelledContext(t *testing.T) {
	if _, err := fake.New().Generate(context.Background(), app.GenerateInput{LessonContent: "x", NumQuestions: 0}); err == nil {
		t.Error("NumQuestions 0 must fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fake.New().Generate(ctx, app.GenerateInput{LessonContent: "algo largo aquí", NumQuestions: 3}); err == nil {
		t.Error("a cancelled context must fail")
	}
}
