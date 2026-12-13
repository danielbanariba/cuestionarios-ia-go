# cuestionarios-ia-go — specification

A small but real full-stack app: lessons are stored in PostgreSQL, an LLM generates
multiple-choice quizzes from a lesson, and learners take the quiz and get scored with
explanations. Backend in Go with Gin and hexagonal architecture; frontend in React +
TypeScript.

Language rule: code, identifiers, comments, tests and logs in English. Everything a
user reads in the UI, and API error `message` strings, in neutral Spanish.

## Repository layout

```
cmd/api/main.go                 wiring only: config, adapters, service, HTTP server, graceful shutdown
internal/domain/                entities, validation, scoring; no imports outside the standard library
internal/app/                   use cases (service) and the ports it needs (interfaces)
internal/adapters/postgres/     repositories with pgx v5 + embedded SQL migrations
internal/adapters/llm/ollama/   QuizGenerator over Ollama's native /api/chat
internal/adapters/llm/anthropic/ QuizGenerator over the official Anthropic Go SDK
internal/adapters/llm/fake/     deterministic QuizGenerator for tests and offline runs
internal/adapters/ratelimit/    RateLimiter: Redis (go-redis) and in-memory
internal/adapters/httpapi/      Gin router, handlers, DTOs, middleware, error mapping
internal/config/                env parsing
docs/openapi.yaml               OpenAPI 3.1 for every endpoint below
web/                            Vite + React + TypeScript frontend
```

Dependency rule: `domain` ← `app` ← `adapters` ← `cmd`. `app` depends only on
`domain` and its own port interfaces; adapters implement ports; only `cmd/api` knows
concrete adapters.

## Domain

- **Lesson**: id (UUID), title (3–120 chars after trim), content (50–8000 chars after trim), created_at.
- **Quiz**: id, lesson_id, status `pending | ready | failed`, error (text, only when failed), model (name of the model that generated it, e.g. `ollama/qwen3.6:27b`), requested_questions (3–10), created_at, questions.
- **Question**: id, position (0-based), prompt (non-empty), options (exactly 4, non-empty, distinct after trim, case-insensitive), correct_index (0–3), explanation (non-empty).
- **Attempt**: id, quiz_id, answers, score (number correct), total, created_at.
- An attempt must answer every question of the quiz exactly once; selected_index 0–3. Attempts are only allowed on `ready` quizzes.
- LLM output is untrusted: every generated question passes the Question validation. If the generator returns a different number of questions than requested, or any invalid question, the quiz becomes `failed` with a Spanish error message; nothing invalid is stored.

## Quiz generation is asynchronous

Generation with the local model takes 1–2 minutes and the public URL sits behind a proxy
that cuts requests at 100 s, so:

1. `POST /api/v1/lessons/{id}/quizzes` checks the rate limit, stores a `pending` quiz and returns **202** immediately.
2. A background goroutine calls the QuizGenerator with a context timeout (`LLM_TIMEOUT`, default `180s`), validates, and stores the questions plus status `ready`, or status `failed` with the error.
3. Concurrency is bounded by a semaphore (`LLM_MAX_CONCURRENCY`, default 1); waiting jobs keep status `pending`.
4. On shutdown, in-flight jobs are cancelled and marked `failed` ("La generación se interrumpió."). On startup, quizzes left `pending` by a previous process are marked `failed` with the same message.
5. The client polls `GET /api/v1/quizzes/{id}` until the status is not `pending`.

## Ports (in `internal/app`)

```go
type LessonRepository interface { Create; Get; List(limit, offset) ([]LessonSummary, total, error) }
type QuizRepository interface { CreatePending; Get; ListByLesson; MarkReady(id, model, questions); MarkFailed(id, msg); FailStalePending(msg) }
type AttemptRepository interface { Create; }
type QuizGenerator interface {
    Generate(ctx context.Context, in GenerateInput) (GenerateOutput, error)
    Name() string // e.g. "ollama/qwen3.6:27b"
}
type GenerateInput struct { LessonTitle, LessonContent string; NumQuestions int }
type GenerateOutput struct { Questions []GeneratedQuestion } // prompt, options, correct_index, explanation
type RateLimiter interface { Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error) }
```

Exact method signatures are the implementer's choice; the names and responsibilities are fixed.

## LLM prompt contract (shared by every real adapter)

System instruction (Spanish): generate `N` multiple-choice questions **only** from the
lesson text, in Spanish, 4 options each, one correct, a one- or two-sentence
explanation that cites the lesson, no trick questions, no questions about facts absent
from the text. Output must match this JSON Schema:

```json
{"type":"object","additionalProperties":false,"required":["questions"],
 "properties":{"questions":{"type":"array","items":{"type":"object","additionalProperties":false,
  "required":["prompt","options","correct_index","explanation"],
  "properties":{"prompt":{"type":"string"},"options":{"type":"array","items":{"type":"string"}},
   "correct_index":{"type":"integer"},"explanation":{"type":"string"}}}}}}
```

- **Ollama**: `POST {OLLAMA_URL}/api/chat` with `{"model": OLLAMA_MODEL, "stream": false, "think": false, "format": <schema above>, "messages": [{"role":"system",...},{"role":"user",...}], "options": {"temperature": 0.2}}`. The answer is a JSON string in `message.content`. A non-200 status or a body with `error` is an error.
- **Anthropic**: official Go SDK `github.com/anthropics/anthropic-sdk-go/v2`; model from `ANTHROPIC_MODEL`, default `claude-opus-5-5`; key from the SDK's own env resolution. Check `stop_reason`; `refusal` is an error. Parse the first text block as JSON (structured output via the SDK's output config if it is available in the installed version; otherwise the prompt requires JSON only and the adapter validates).
- **Fake**: deterministic; builds questions from the lesson's sentences. Used by tests and when `LLM_PROVIDER=fake`.

## HTTP API (base `/api/v1`, JSON, snake_case)

| Method | Path | Success | Errors |
|---|---|---|---|
| GET | `/health` | 200 `{"status":"ok","llm":"<generator name>"}` | |
| POST | `/lessons` | 201 Lesson | 422 |
| GET | `/lessons?limit=20&offset=0` | 200 `{"items":[LessonSummary],"total":n}` (limit 1–100) | 422 |
| GET | `/lessons/{id}` | 200 Lesson | 404, 422 (bad UUID) |
| POST | `/lessons/{id}/quizzes` body `{"num_questions":5}` (optional, default 5, 3–10) | 202 Quiz | 404, 422, 429 + `Retry-After` header (seconds) |
| GET | `/lessons/{id}/quizzes` | 200 `{"items":[QuizSummary]}` newest first | 404 |
| GET | `/quizzes/{id}` | 200 Quiz | 404 |
| POST | `/quizzes/{id}/attempts` body `{"answers":[{"question_id":"…","selected_index":1}]}` | 201 Attempt | 404, 409 (quiz not ready), 422 |

Shapes:

```
Lesson        {id, title, content, created_at}
LessonSummary {id, title, created_at, quiz_count}
QuizSummary   {id, status, model, question_count, created_at}
Quiz          {id, lesson_id, status, error, model, requested_questions, created_at,
               questions: [{id, position, prompt, options}]}      // NEVER correct_index or explanation
Attempt       {id, quiz_id, score, total, created_at,
               results: [{question_id, prompt, selected_index, correct_index, is_correct, explanation}]}
Error         {"error": {"code": "validation_error|not_found|conflict|rate_limited|internal",
                         "message": "<Spanish>", "fields": {"<field>": "<Spanish>"}}}   // fields optional
```

`error` in Quiz is `null` unless failed. Timestamps are RFC 3339 UTC. Rate-limit key:
client IP, only on quiz generation: the `CF-Connecting-IP` header when the direct peer
is loopback or a private address (the local tunnel), else Gin's `ClientIP()`; from a
public peer the header is ignored so a client cannot choose its own key. Unknown routes → 404 Error shape. Request bodies over 64 KB → 413.

## Config (env)

`PORT` (8080), `DATABASE_URL` (required), `REDIS_URL` (optional; empty → in-memory
limiter), `RATE_LIMIT_PER_HOUR` (5), `LLM_PROVIDER` (`ollama|anthropic|fake`, default
`fake`), `OLLAMA_URL` (`http://127.0.0.1:11434`), `OLLAMA_MODEL` (`qwen3.6:27b`),
`ANTHROPIC_MODEL` (`claude-opus-5-5`), `LLM_TIMEOUT` (`180s`), `LLM_MAX_CONCURRENCY` (1),
`CORS_ORIGINS` (comma list, default empty = no CORS headers), `HTTP_ADDR` (listen address, default `:` + `PORT`), `WEB_DIR` (optional: built frontend served for every non-`/api/` GET, with `index.html` as fallback for client-side routes).

## Frontend (web/)

Vite + React + TypeScript, no UI framework; plain CSS with a clean, readable look.
Talks to `/api/v1` on the same origin (Vite dev proxy to `http://127.0.0.1:8080`).

- **Lecciones**: list (title, date, number of quizzes), form to create a lesson with client-side length checks that mirror the API, server field errors shown under each field.
- **Lección**: content, its quizzes, a "Generar cuestionario" action with 3–10 questions. While `pending`, poll every 2 s with a visible "Generando con IA… puede tardar un par de minutos" state; stop polling on `ready`/`failed` and on unmount. Show 429 as "Alcanzaste el límite de generaciones por hora. Intenta de nuevo en N minutos." (N from `Retry-After`).
- **Cuestionario**: one radio group per question, submit enabled only when all are answered; results show score, each question marked correct/incorrect, the correct option and the explanation.
- Routing with `react-router` (`/`, `/lecciones/:id`, `/cuestionarios/:id`).
