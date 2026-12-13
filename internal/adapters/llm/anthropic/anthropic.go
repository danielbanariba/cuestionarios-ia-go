// Package anthropic implements app.QuizGenerator over the official Anthropic Go SDK.
package anthropic

import (
	"context"
	"errors"
	"fmt"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/llm/prompt"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

const maxTokens = 16000

// ErrRefused is returned when the model declines to answer (stop_reason "refusal").
var ErrRefused = errors.New("anthropic: the model refused the request")

// Generator asks a Claude model for quiz questions.
type Generator struct {
	client sdk.Client
	model  string
}

// New builds a Generator. The API key is resolved by the SDK itself
// (ANTHROPIC_API_KEY); extra options are applied after the environment defaults.
func New(model string, opts ...option.RequestOption) *Generator {
	return &Generator{client: sdk.NewClient(opts...), model: model}
}

// Name implements app.QuizGenerator.
func (g *Generator) Name() string { return "anthropic/" + g.model }

// Generate implements app.QuizGenerator.
//
// No sampling parameters and no thinking configuration are sent: the target
// models reject them with a 400. The answer shape is enforced with the API's
// structured output (output_config.format) and validated again by the parser.
func (g *Generator) Generate(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
	resp, err := g.client.Messages.New(ctx, sdk.MessageNewParams{
		Model:     sdk.Model(g.model),
		MaxTokens: maxTokens,
		System:    []sdk.TextBlockParam{{Text: prompt.System(in.NumQuestions)}},
		Messages: []sdk.MessageParam{
			sdk.NewUserMessage(sdk.NewTextBlock(prompt.User(in))),
		},
		OutputConfig: sdk.OutputConfigParam{
			Format: sdk.JSONOutputFormatParam{Schema: prompt.Schema()},
		},
	})
	if err != nil {
		return app.GenerateOutput{}, fmt.Errorf("anthropic: request failed: %w", err)
	}

	switch resp.StopReason {
	case sdk.StopReasonRefusal:
		return app.GenerateOutput{}, ErrRefused
	case sdk.StopReasonMaxTokens:
		return app.GenerateOutput{}, errors.New("anthropic: the answer was cut off at max_tokens")
	}

	for _, block := range resp.Content {
		if text, ok := block.AsAny().(sdk.TextBlock); ok {
			out, err := prompt.Parse(text.Text)
			if err != nil {
				return app.GenerateOutput{}, fmt.Errorf("anthropic: %w", err)
			}
			return out, nil
		}
	}
	return app.GenerateOutput{}, errors.New("anthropic: the response has no text block")
}
