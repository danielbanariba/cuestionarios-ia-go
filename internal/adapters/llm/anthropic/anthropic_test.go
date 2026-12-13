package anthropic_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/anthropic"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/prompt"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

const questionsJSON = `{"questions":[{"prompt":"¿P?","options":["a","b","c","d"],"correct_index":3,"explanation":"E."}]}`

var input = app.GenerateInput{LessonTitle: "Título", LessonContent: "Contenido de la lección.", NumQuestions: 1}

func message(t *testing.T, stopReason string, blocks ...map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
		"content": blocks, "stop_reason": stopReason, "stop_sequence": nil,
		"usage": map[string]int{"input_tokens": 10, "output_tokens": 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

func newGen(srv *httptest.Server) *anthropic.Generator {
	return anthropic.New("claude-opus-5-5",
		option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))
}

func serve(t *testing.T, status int, body string, capture *[]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if capture != nil {
			*capture, _ = io.ReadAll(r.Body)
		}
		if r.URL.Path != "/v1/messages" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test" {
			t.Errorf("Authorization = %q, want the configured API key as a bearer token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGenerateHappyPathAndRequestShape(t *testing.T) {
	var sent []byte
	srv := serve(t, 200, message(t, "end_turn", text(questionsJSON)), &sent)

	g := newGen(srv)
	out, err := g.Generate(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Questions) != 1 || out.Questions[0].CorrectIndex != 3 || out.Questions[0].Options[3] != "d" {
		t.Fatalf("output = %+v", out)
	}
	if g.Name() != "anthropic/claude-opus-5-5" {
		t.Errorf("Name = %q", g.Name())
	}

	var req map[string]any
	if err := json.Unmarshal(sent, &req); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
	if req["model"] != "claude-opus-5-5" || req["max_tokens"] != float64(16000) {
		t.Errorf("model/max_tokens = %v/%v", req["model"], req["max_tokens"])
	}
	// These parameters return 400 on the target model; sending any of them breaks every generation.
	for _, forbidden := range []string{"temperature", "top_p", "top_k", "thinking"} {
		if _, present := req[forbidden]; present {
			t.Errorf("request must not contain %q", forbidden)
		}
	}
	oc, _ := req["output_config"].(map[string]any)
	format, _ := oc["format"].(map[string]any)
	schema, _ := format["schema"].(map[string]any)
	if format["type"] != "json_schema" || schema["additionalProperties"] != false {
		t.Errorf("output_config.format must be the JSON schema, got %v", req["output_config"])
	}
	sys, _ := req["system"].([]any)
	if len(sys) != 1 || !strings.Contains(sys[0].(map[string]any)["text"].(string), "exactamente 1 preguntas") {
		t.Errorf("system = %v", req["system"])
	}
	msgs, _ := req["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["role"] != "user" || !strings.Contains(string(sent), "Contenido de la lección.") {
		t.Errorf("messages = %v", req["messages"])
	}
}

func TestGenerateRefusalIsAnError(t *testing.T) {
	// A refusal may still carry text; it must never be parsed as a quiz.
	srv := serve(t, 200, message(t, "refusal", text(questionsJSON)), nil)
	_, err := newGen(srv).Generate(context.Background(), input)
	if !errors.Is(err, anthropic.ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
}

func TestGenerateFailures(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		malformed bool
		wantInErr string
	}{
		{"truncated by max_tokens", 200, message(t, "max_tokens", text(questionsJSON[:20])), false, "max_tokens"},
		{"not json", 200, message(t, "end_turn", text("Aquí tienes el cuestionario")), true, ""},
		{"wrong json shape", 200, message(t, "end_turn", text(`{"items":[]}`)), true, ""},
		{"no text block", 200, message(t, "end_turn"), false, "no text block"},
		{"invalid request status", 400, `{"type":"error","error":{"type":"invalid_request_error","message":"temperature is not supported"}}`, false, "temperature is not supported"},
		{"server error", 500, `{"type":"error","error":{"type":"api_error","message":"overloaded"}}`, false, "overloaded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := serve(t, tt.status, tt.body, nil)
			_, err := newGen(srv).Generate(context.Background(), input)
			if err == nil {
				t.Fatal("want an error")
			}
			if tt.malformed != errors.Is(err, prompt.ErrMalformed) {
				t.Fatalf("errors.Is(ErrMalformed) mismatch, want %v: %v", tt.malformed, err)
			}
			if tt.wantInErr != "" && !strings.Contains(err.Error(), tt.wantInErr) {
				t.Fatalf("error %q should mention %q", err, tt.wantInErr)
			}
		})
	}
}

func TestGenerateSkipsNonTextBlocksAndReadsFirstText(t *testing.T) {
	body := message(t, "end_turn",
		map[string]any{"type": "thinking", "thinking": "hmm", "signature": "sig"},
		text(questionsJSON), text(`{"questions":[]}`))
	srv := serve(t, 200, body, nil)
	out, err := newGen(srv).Generate(context.Background(), input)
	if err != nil || len(out.Questions) != 1 {
		t.Fatalf("out = %+v, err = %v; want the first text block", out, err)
	}
}
