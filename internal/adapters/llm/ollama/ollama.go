// Package ollama implements app.QuizGenerator over Ollama's native /api/chat.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/prompt"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

const maxResponseBytes = 4 << 20

// Generator talks to an Ollama server.
type Generator struct {
	baseURL string
	model   string
	client  *http.Client
}

// New builds a Generator. A nil client means http.DefaultClient; the caller's
// context bounds each request, so no client-level timeout is set.
func New(baseURL, model string, client *http.Client) *Generator {
	if client == nil {
		client = http.DefaultClient
	}
	return &Generator{baseURL: strings.TrimRight(baseURL, "/"), model: model, client: client}
}

// Name implements app.QuizGenerator.
func (g *Generator) Name() string { return "ollama/" + g.model }

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string          `json:"model"`
	Stream   bool            `json:"stream"`
	Think    bool            `json:"think"`
	Format   json.RawMessage `json:"format"`
	Messages []message       `json:"messages"`
	Options  struct {
		Temperature float64 `json:"temperature"`
	} `json:"options"`
}

type chatResponse struct {
	Message message `json:"message"`
	Done    bool    `json:"done"`
	Error   string  `json:"error"`
}

// Generate implements app.QuizGenerator.
func (g *Generator) Generate(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
	req := chatRequest{
		Model:  g.model,
		Stream: false,
		Think:  false,
		Format: prompt.SchemaRaw(),
		Messages: []message{
			{Role: "system", Content: prompt.System(in.NumQuestions)},
			{Role: "user", Content: prompt.User(in)},
		},
	}
	req.Options.Temperature = 0.2
	body, err := json.Marshal(req)
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: read response: %w", err)
	}

	var parsed chatResponse
	jsonErr := json.Unmarshal(raw, &parsed)
	if resp.StatusCode != http.StatusOK {
		detail := parsed.Error
		if detail == "" {
			detail = truncate(string(raw), 200)
		}
		return app.GenerateOutput{}, fmt.Errorf("ollama: status %d: %s", resp.StatusCode, detail)
	}
	if jsonErr != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: decode response: %w", jsonErr)
	}
	if parsed.Error != "" {
		return app.GenerateOutput{}, fmt.Errorf("ollama: %s", parsed.Error)
	}
	if strings.TrimSpace(parsed.Message.Content) == "" {
		return app.GenerateOutput{}, errors.New("ollama: empty message content")
	}
	out, err := prompt.Parse(parsed.Message.Content)
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("ollama: %w", err)
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
