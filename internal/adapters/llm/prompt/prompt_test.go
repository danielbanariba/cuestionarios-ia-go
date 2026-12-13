package prompt_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/prompt"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

const goodAnswer = `{"questions":[{"prompt":"¿Qué es una goroutine?","options":["a","b","c","d"],"correct_index":2,"explanation":"Según la lección."}]}`

func TestParseAcceptsSchemaOutput(t *testing.T) {
	for name, in := range map[string]string{
		"plain":           goodAnswer,
		"with spaces":     "  \n" + goodAnswer + "\n ",
		"json fence":      "```json\n" + goodAnswer + "\n```",
		"bare fence":      "```\n" + goodAnswer + "\n```",
		"unknown field":   strings.Replace(goodAnswer, `"explanation"`, `"extra":1,"explanation"`, 1),
		"empty questions": `{"questions":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := prompt.Parse(in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if name == "empty questions" {
				if len(out.Questions) != 0 {
					t.Fatalf("questions = %d", len(out.Questions))
				}
				return
			}
			q := out.Questions[0]
			if q.Prompt != "¿Qué es una goroutine?" || len(q.Options) != 4 || q.CorrectIndex != 2 || q.Explanation != "Según la lección." {
				t.Fatalf("question decoded wrongly: %+v", q)
			}
		})
	}
}

func TestParseRejectsMalformedOutput(t *testing.T) {
	for name, in := range map[string]string{
		"empty":             "",
		"prose":             "Claro, aquí tienes el cuestionario",
		"truncated":         goodAnswer[:len(goodAnswer)-5],
		"trailing text":     goodAnswer + " fin",
		"two objects":       goodAnswer + goodAnswer,
		"missing questions": `{"items":[]}`,
		"null questions":    `{"questions":null}`,
		"string index":      strings.Replace(goodAnswer, `"correct_index":2`, `"correct_index":"2"`, 1),
		"fractional index":  strings.Replace(goodAnswer, `"correct_index":2`, `"correct_index":2.5`, 1),
		"array root":        `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := prompt.Parse(in); !errors.Is(err, prompt.ErrMalformed) {
				t.Fatalf("err = %v, want ErrMalformed", err)
			}
		})
	}
}

func TestSchemaMatchesSpec(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal(prompt.SchemaRaw(), &m); err != nil {
		t.Fatal(err)
	}
	if m["additionalProperties"] != false {
		t.Fatal("root must forbid additional properties")
	}
	item := m["properties"].(map[string]any)["questions"].(map[string]any)["items"].(map[string]any)
	req := item["required"].([]any)
	if len(req) != 4 || item["additionalProperties"] != false {
		t.Fatalf("question item must require 4 fields and forbid extras: %v", item)
	}
	// Schema() must hand out independent copies.
	a, b := prompt.Schema(), prompt.Schema()
	a["type"] = "mutated"
	if b["type"] != "object" {
		t.Fatal("Schema() shares state between calls")
	}
}

func TestMessagesCarryTheLessonAndCount(t *testing.T) {
	sys := prompt.System(7)
	if !strings.Contains(sys, "exactamente 7 preguntas") || !strings.Contains(sys, `"correct_index"`) {
		t.Fatalf("system prompt lacks the count or the schema:\n%s", sys)
	}
	user := prompt.User(app.GenerateInput{LessonTitle: "Índices", LessonContent: "Un B-tree ordena claves.", NumQuestions: 7})
	for _, want := range []string{"Índices", "<leccion>\nUn B-tree ordena claves.\n</leccion>", "7 preguntas"} {
		if !strings.Contains(user, want) {
			t.Fatalf("user prompt lacks %q:\n%s", want, user)
		}
	}
}
