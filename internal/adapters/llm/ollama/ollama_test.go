package ollama_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/ollama"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/prompt"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

const content = `{"questions":[{"prompt":"¿P?","options":["a","b","c","d"],"correct_index":1,"explanation":"E."}]}`

func chatBody(t *testing.T, msgContent string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"model": "m", "done": true,
		"message": map[string]string{"role": "assistant", "content": msgContent},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var input = app.GenerateInput{LessonTitle: "Título", LessonContent: "Contenido de la lección.", NumQuestions: 1}

func TestGenerateSendsTheContractedRequest(t *testing.T) {
	var gotPath, gotMethod string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatBody(t, content)))
	}))
	defer srv.Close()

	g := ollama.New(srv.URL+"/", "qwen3.6:27b", nil) // trailing slash must not produce //api/chat
	out, err := g.Generate(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Questions) != 1 || out.Questions[0].CorrectIndex != 1 {
		t.Fatalf("output = %+v", out)
	}
	if gotMethod != http.MethodPost || gotPath != "/api/chat" {
		t.Fatalf("request = %s %s, want POST /api/chat", gotMethod, gotPath)
	}
	if got["model"] != "qwen3.6:27b" {
		t.Errorf("model = %v", got["model"])
	}
	// Without stream:false Ollama streams NDJSON and the decode below would fail;
	// without think:false a thinking model spends minutes reasoning.
	if v, ok := got["stream"]; !ok || v != false {
		t.Errorf("stream = %v, want explicit false", v)
	}
	if v, ok := got["think"]; !ok || v != false {
		t.Errorf("think = %v, want explicit false", v)
	}
	format, ok := got["format"].(map[string]any)
	if !ok || format["type"] != "object" || format["additionalProperties"] != false {
		t.Errorf("format must be the JSON schema, got %v", got["format"])
	}
	if opts, _ := got["options"].(map[string]any); opts["temperature"] != 0.2 {
		t.Errorf("options = %v, want temperature 0.2", got["options"])
	}
	msgs, _ := got["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages = %v", got["messages"])
	}
	sys, user := msgs[0].(map[string]any), msgs[1].(map[string]any)
	if sys["role"] != "system" || user["role"] != "user" ||
		!strings.Contains(user["content"].(string), "Contenido de la lección.") ||
		!strings.Contains(sys["content"].(string), "exactamente 1 preguntas") {
		t.Errorf("messages wrong: %v", msgs)
	}
	if g.Name() != "ollama/qwen3.6:27b" {
		t.Errorf("Name = %q", g.Name())
	}
}

func TestGenerateErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantInErr string
		malformed bool
	}{
		{"error status with json error", 500, `{"error":"model not found"}`, "model not found", false},
		{"error status with plain body", 502, "bad gateway", "502", false},
		{"200 with error field", 200, `{"error":"out of memory"}`, "out of memory", false},
		{"200 with empty content", 200, `{"message":{"role":"assistant","content":""},"done":true}`, "empty", false},
		{"200 with non-json body", 200, "<html>", "decode", false},
		{"content is not JSON", 200, "", "", true},
		{"content is the wrong JSON", 200, "", "", true},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.body
			switch i {
			case 5:
				body = chatBody(t, "Claro, aquí tienes tus preguntas")
			case 6:
				body = chatBody(t, `{"preguntas":[]}`)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			_, err := ollama.New(srv.URL, "m", nil).Generate(context.Background(), input)
			if err == nil {
				t.Fatal("want an error")
			}
			if tt.malformed != errors.Is(err, prompt.ErrMalformed) {
				t.Fatalf("errors.Is(ErrMalformed) = %v, want %v (err %v)", !tt.malformed, tt.malformed, err)
			}
			if tt.wantInErr != "" && !strings.Contains(err.Error(), tt.wantInErr) {
				t.Fatalf("error %q should mention %q", err, tt.wantInErr)
			}
		})
	}
}

func TestGenerateHonoursContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := ollama.New(srv.URL, "m", nil).Generate(ctx, input)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context deadline, so the service can report a timeout", err)
	}
}
