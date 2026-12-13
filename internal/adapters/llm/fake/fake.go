// Package fake implements a deterministic app.QuizGenerator that builds
// cloze-style questions from the lesson's own sentences. It needs no network
// and is used by tests and by LLM_PROVIDER=fake.
package fake

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
)

// Generator is the deterministic generator.
type Generator struct{}

// New returns a Generator.
func New() *Generator { return &Generator{} }

// Name implements app.QuizGenerator.
func (*Generator) Name() string { return "fake/deterministic" }

var sentenceSplit = regexp.MustCompile(`[.!?\n]+`)

var fillers = []string{"Ninguna de las anteriores", "Todas las anteriores", "No se menciona en la lección"}

// Generate implements app.QuizGenerator. The same input always yields the same
// output, and the output always passes domain validation.
func (*Generator) Generate(ctx context.Context, in app.GenerateInput) (app.GenerateOutput, error) {
	if err := ctx.Err(); err != nil {
		return app.GenerateOutput{}, err
	}
	if in.NumQuestions < 1 {
		return app.GenerateOutput{}, fmt.Errorf("fake: NumQuestions must be positive, got %d", in.NumQuestions)
	}
	sentences := sentencesOf(in.LessonContent)
	if len(sentences) == 0 {
		sentences = []string{strings.TrimSpace(in.LessonTitle)}
	}
	vocabulary := vocabularyOf(in.LessonContent + " " + in.LessonTitle)

	out := app.GenerateOutput{Questions: make([]app.GeneratedQuestion, 0, in.NumQuestions)}
	for i := 0; i < in.NumQuestions; i++ {
		sentence := sentences[i%len(sentences)]
		round := i / len(sentences) // a reused sentence hides a different word
		out.Questions = append(out.Questions, buildQuestion(i, sentence, round, vocabulary))
	}
	return out, nil
}

func buildQuestion(i int, sentence string, round int, vocabulary []string) app.GeneratedQuestion {
	words := strings.Fields(sentence)
	answer, at := pickWord(words, round)

	blanked := make([]string, len(words))
	copy(blanked, words)
	if at >= 0 {
		blanked[at] = strings.Replace(words[at], answer, "_____", 1)
	}
	prompt := fmt.Sprintf("Completa el fragmento de la lección: «%s»", strings.Join(blanked, " "))
	if at < 0 {
		answer = "No se menciona en la lección"
		prompt = fmt.Sprintf("¿Qué tema trata la lección? «%s»", sentence)
	}

	// The correct option goes to position i%4; distractors fill the rest in order.
	taken := map[string]bool{strings.ToLower(answer): true}
	distractors := make([]string, 0, 3)
	for _, w := range vocabulary {
		if len(distractors) == 3 {
			break
		}
		if !taken[strings.ToLower(w)] {
			taken[strings.ToLower(w)] = true
			distractors = append(distractors, w)
		}
	}
	for _, f := range fillers {
		if len(distractors) == 3 {
			break
		}
		if !taken[strings.ToLower(f)] {
			taken[strings.ToLower(f)] = true
			distractors = append(distractors, f)
		}
	}

	correct := i % 4
	options := make([]string, 0, 4)
	next := 0
	for pos := 0; pos < 4; pos++ {
		if pos == correct {
			options = append(options, answer)
			continue
		}
		options = append(options, distractors[next])
		next++
	}
	return app.GeneratedQuestion{
		Prompt:       prompt,
		Options:      options,
		CorrectIndex: correct,
		Explanation:  fmt.Sprintf("Según la lección: «%s».", sentence),
	}
}

// pickWord chooses the (round)-th longest distinct word of at least 4 letters.
// It returns the cleaned word and its index in words, or -1 when none qualifies.
func pickWord(words []string, round int) (string, int) {
	type cand struct {
		clean string
		idx   int
	}
	var cands []cand
	seen := map[string]bool{}
	for idx, w := range words {
		c := clean(w)
		if len([]rune(c)) < 4 || seen[strings.ToLower(c)] {
			continue
		}
		seen[strings.ToLower(c)] = true
		cands = append(cands, cand{c, idx})
	}
	if len(cands) == 0 {
		return "", -1
	}
	// Stable selection sort by descending rune length keeps the output deterministic.
	for a := 0; a < len(cands); a++ {
		best := a
		for b := a + 1; b < len(cands); b++ {
			if len([]rune(cands[b].clean)) > len([]rune(cands[best].clean)) {
				best = b
			}
		}
		cands[a], cands[best] = cands[best], cands[a]
		if a > round {
			break
		}
	}
	c := cands[round%len(cands)]
	return c.clean, c.idx
}

func clean(w string) string {
	return strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func sentencesOf(content string) []string {
	var out []string
	for _, s := range sentenceSplit.Split(content, -1) {
		if s = strings.TrimSpace(s); len([]rune(s)) >= 12 {
			out = append(out, s)
		}
	}
	return out
}

func vocabularyOf(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(text) {
		c := clean(w)
		if len([]rune(c)) < 4 || seen[strings.ToLower(c)] {
			continue
		}
		seen[strings.ToLower(c)] = true
		out = append(out, c)
	}
	return out
}
