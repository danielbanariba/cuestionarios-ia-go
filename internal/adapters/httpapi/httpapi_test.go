package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/adapters/httpapi"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/app/apptest"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

type testEnv struct {
	router  *gin.Engine
	svc     *app.Service
	mem     *apptest.Memory
	gen     *apptest.Generator
	limiter *apptest.Limiter
}

func newEnv(t *testing.T, corsOrigins ...string) *testEnv {
	t.Helper()
	mem := apptest.NewMemory()
	e := &testEnv{mem: mem, gen: &apptest.Generator{NameValue: "fake/test"}, limiter: &apptest.Limiter{}}
	e.svc = app.NewService(app.Deps{
		Lessons: mem.Lessons, Quizzes: mem.Quizzes, Attempts: mem.Attempts,
		Generator: e.gen, Limiter: e.limiter,
	}, app.Config{LLMTimeout: 5 * time.Second})
	e.router = httpapi.NewRouter(e.svc, httpapi.Options{CORSOrigins: corsOrigins})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = e.svc.Shutdown(ctx)
	})
	return e
}

func (e *testEnv) do(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func obj(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("response is not a JSON object: %v\n%s", err, rec.Body.String())
	}
	return m
}

// wantError asserts the status and the {"error":{code,message}} shape and returns the error object.
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want JSON", ct)
	}
	top := obj(t, rec)
	if len(top) != 1 {
		t.Fatalf("an error body has exactly one key, got %v", top)
	}
	e, ok := top["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error object: %s", rec.Body.String())
	}
	if e["code"] != code {
		t.Fatalf("code = %v, want %s", e["code"], code)
	}
	if msg, _ := e["message"].(string); msg == "" {
		t.Fatalf("message must be a non-empty Spanish string: %v", e)
	}
	return e
}

func wantField(t *testing.T, errObj map[string]any, field string) {
	t.Helper()
	fields, _ := errObj["fields"].(map[string]any)
	if s, _ := fields[field].(string); s == "" {
		t.Fatalf("want a message for field %q, got fields %v", field, errObj["fields"])
	}
}

const validContent = "Las goroutines son funciones ligeras que se ejecutan de forma concurrente en Go."

func (e *testEnv) lesson(t *testing.T) string {
	t.Helper()
	rec := e.do("POST", "/api/v1/lessons", fmt.Sprintf(`{"title":"Concurrencia","content":%q}`, validContent))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create lesson: %d %s", rec.Code, rec.Body.String())
	}
	return obj(t, rec)["id"].(string)
}

func (e *testEnv) requestQuiz(t *testing.T, lessonID, body string) string {
	t.Helper()
	rec := e.do("POST", "/api/v1/lessons/"+lessonID+"/quizzes", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("request quiz: %d %s", rec.Code, rec.Body.String())
	}
	return obj(t, rec)["id"].(string)
}

func (e *testEnv) waitStatus(t *testing.T, quizID, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		rec := e.do("GET", "/api/v1/quizzes/"+quizID, "")
		q := obj(t, rec)
		if q["status"] == want {
			return q
		}
		if time.Now().After(deadline) {
			t.Fatalf("quiz stuck in %v, want %s", q["status"], want)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func TestHealth(t *testing.T) {
	rec := newEnv(t).do("GET", "/api/v1/health", "")
	got := obj(t, rec)
	if rec.Code != 200 || got["status"] != "ok" || got["llm"] != "fake/test" || len(got) != 2 {
		t.Fatalf("health = %d %v", rec.Code, got)
	}
}

func TestCreateLesson201(t *testing.T) {
	e := newEnv(t)
	rec := e.do("POST", "/api/v1/lessons", fmt.Sprintf(`{"title":"  Índices  ","content":%q}`, "  "+validContent+"  "))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	l := obj(t, rec)
	if l["title"] != "Índices" || l["content"] != validContent || l["id"] == "" {
		t.Fatalf("lesson = %v", l)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`).MatchString(l["created_at"].(string)) {
		t.Fatalf("created_at = %v, want RFC 3339 UTC", l["created_at"])
	}
	if len(l) != 4 {
		t.Fatalf("Lesson has exactly id,title,content,created_at; got %v", l)
	}
}

func TestCreateLesson422(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		fields []string
	}{
		{"short title and content", `{"title":"ab","content":"corto"}`, []string{"title", "content"}},
		{"missing fields", `{}`, []string{"title", "content"}},
		{"title wrong type", `{"title":5,"content":"` + validContent + `"}`, []string{"title"}},
		{"malformed JSON", `{"title":`, nil},
		{"empty body", ``, nil},
		{"trailing data", `{"title":"abc","content":"` + validContent + `"} {}`, nil},
		{"array body", `[]`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			rec := e.do("POST", "/api/v1/lessons", tt.body)
			errObj := wantError(t, rec, 422, "validation_error")
			for _, f := range tt.fields {
				wantField(t, errObj, f)
			}
			if _, _, err := e.svc.ListLessons(context.Background(), 10, 0); err != nil {
				t.Fatal(err)
			}
			if items, total, _ := e.svc.ListLessons(context.Background(), 10, 0); total != 0 || len(items) != 0 {
				t.Fatalf("an invalid lesson was stored")
			}
		})
	}
}

func TestBodyOver64KBIs413(t *testing.T) {
	e := newEnv(t)
	huge := `{"title":"abc","content":"` + strings.Repeat("a", 70<<10) + `"}`

	// Declared Content-Length: rejected before reading.
	wantError(t, e.do("POST", "/api/v1/lessons", huge), 413, "validation_error")

	// Unknown length (chunked): rejected while reading.
	req := httptest.NewRequest("POST", "/api/v1/lessons", strings.NewReader(huge))
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	wantError(t, rec, 413, "validation_error")

	// The limit applies to every endpoint that reads a body.
	id := e.lesson(t)
	wantError(t, e.do("POST", "/api/v1/lessons/"+id+"/quizzes", huge), 413, "validation_error")

	// 8000 two-byte characters (16 KB) are fine.
	ok := fmt.Sprintf(`{"title":"abc","content":%q}`, strings.Repeat("é", 8000))
	if rec := e.do("POST", "/api/v1/lessons", ok); rec.Code != 201 {
		t.Fatalf("a maximal valid lesson must be accepted, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestListLessons(t *testing.T) {
	e := newEnv(t)
	first := e.lesson(t)
	e.lesson(t)
	e.lesson(t)
	e.requestQuiz(t, first, "")

	rec := e.do("GET", "/api/v1/lessons", "")
	got := obj(t, rec)
	items := got["items"].([]any)
	if rec.Code != 200 || got["total"] != float64(3) || len(items) != 3 {
		t.Fatalf("list = %d %v", rec.Code, got)
	}
	last := items[2].(map[string]any)
	if last["id"] != first || last["quiz_count"] != float64(1) || len(last) != 4 {
		t.Fatalf("oldest lesson summary = %v", last)
	}

	paged := obj(t, e.do("GET", "/api/v1/lessons?limit=1&offset=2", ""))
	if len(paged["items"].([]any)) != 1 || paged["total"] != float64(3) {
		t.Fatalf("paged = %v", paged)
	}
	past := obj(t, e.do("GET", "/api/v1/lessons?offset=99", ""))
	if past["items"] == nil || len(past["items"].([]any)) != 0 {
		t.Fatalf("a page past the end must be an empty array, got %v", past)
	}

	for _, q := range []string{"limit=0", "limit=101", "limit=abc", "offset=-1", "offset=x", "limit=1.5"} {
		wantError(t, e.do("GET", "/api/v1/lessons?"+q, ""), 422, "validation_error")
	}
}

func TestGetLesson(t *testing.T) {
	e := newEnv(t)
	id := e.lesson(t)
	if rec := e.do("GET", "/api/v1/lessons/"+id, ""); rec.Code != 200 || obj(t, rec)["id"] != id {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	wantError(t, e.do("GET", "/api/v1/lessons/00000000-0000-4000-8000-000000000000", ""), 404, "not_found")
	wantField(t, wantError(t, e.do("GET", "/api/v1/lessons/not-a-uuid", ""), 422, "validation_error"), "id")
}

func TestRequestQuiz202(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want float64
	}{
		"no body":          {"", 5},
		"empty object":     {"{}", 5},
		"null num":         {`{"num_questions":null}`, 5},
		"explicit":         {`{"num_questions":7}`, 7},
		"minimum":          {`{"num_questions":3}`, 3},
		"maximum":          {`{"num_questions":10}`, 10},
		"unknown field ok": {`{"num_questions":4,"extra":true}`, 4},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.lesson(t)
			rec := e.do("POST", "/api/v1/lessons/"+id+"/quizzes", tc.body)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			q := obj(t, rec)
			if q["requested_questions"] != tc.want || q["status"] != "pending" || q["lesson_id"] != id {
				t.Fatalf("quiz = %v", q)
			}
			// null / [] (not absent, not "null") so clients can iterate without guards.
			if q["error"] != nil || !strings.Contains(rec.Body.String(), `"error":null`) {
				t.Fatalf("error must be an explicit null while not failed: %s", rec.Body.String())
			}
			if qs, ok := q["questions"].([]any); !ok || len(qs) != 0 {
				t.Fatalf("questions must be an empty array, got %v", q["questions"])
			}
		})
	}
}

func TestRequestQuizErrors(t *testing.T) {
	e := newEnv(t)
	id := e.lesson(t)
	for _, body := range []string{`{"num_questions":2}`, `{"num_questions":11}`, `{"num_questions":0}`, `{"num_questions":-1}`, `{"num_questions":"5"}`, `{"num_questions":5.5}`} {
		errObj := wantError(t, e.do("POST", "/api/v1/lessons/"+id+"/quizzes", body), 422, "validation_error")
		wantField(t, errObj, "num_questions")
	}
	wantError(t, e.do("POST", "/api/v1/lessons/"+id+"/quizzes", `{bad`), 422, "validation_error")
	wantError(t, e.do("POST", "/api/v1/lessons/00000000-0000-4000-8000-000000000000/quizzes", ""), 404, "not_found")
	wantError(t, e.do("POST", "/api/v1/lessons/xyz/quizzes", ""), 404, "not_found")
	if e.mem.QuizCount() != 0 || e.gen.Calls() != 0 {
		t.Fatalf("rejected requests created work: quizzes=%d generator calls=%d", e.mem.QuizCount(), e.gen.Calls())
	}
}

func TestRequestQuiz429(t *testing.T) {
	for name, tc := range map[string]struct {
		retry   time.Duration
		header  string
		message string
	}{
		"whole minutes":      {12 * time.Minute, "720", "en 12 minutos."},
		"rounds seconds up":  {1200 * time.Millisecond, "2", "en 1 minuto."},
		"never zero":         {0, "1", "en 1 minuto."},
		"sub-millisecond":    {time.Microsecond, "1", "en 1 minuto."},
		"just over a minute": {61 * time.Second, "61", "en 2 minutos."},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.lesson(t)
			e.limiter.Deny, e.limiter.RetryAfter = true, tc.retry
			rec := e.do("POST", "/api/v1/lessons/"+id+"/quizzes", `{"num_questions":5}`)
			errObj := wantError(t, rec, 429, "rate_limited")
			if got := rec.Header().Get("Retry-After"); got != tc.header {
				t.Fatalf("Retry-After = %q, want %q", got, tc.header)
			}
			if !strings.Contains(errObj["message"].(string), tc.message) {
				t.Fatalf("message = %q, want it to contain %q", errObj["message"], tc.message)
			}
			if e.mem.QuizCount() != 0 {
				t.Fatal("a rate-limited request must not create a quiz")
			}
		})
	}
}

func TestRateLimitKey(t *testing.T) {
	tests := []struct {
		name    string
		remote  string
		headers []string
		want    string
	}{
		{"CF-Connecting-IP wins", "10.0.0.5:1234", []string{"CF-Connecting-IP", "203.0.113.9", "X-Forwarded-For", "198.51.100.1"}, "203.0.113.9"},
		{"CF header with spaces from the local tunnel", "127.0.0.1:1", []string{"CF-Connecting-IP", " 203.0.113.9 "}, "203.0.113.9"},
		{"CF header that is not an IP is ignored", "127.0.0.1:1", []string{"CF-Connecting-IP", strings.Repeat("x", 500)}, "127.0.0.1"},
		{"public client cannot spoof CF-Connecting-IP", "192.0.2.1:1", []string{"CF-Connecting-IP", "203.0.113.9"}, "192.0.2.1"},
		{"public client cannot spoof X-Forwarded-For", "192.0.2.1:1", []string{"X-Forwarded-For", "198.51.100.1"}, "192.0.2.1"},
		{"private proxy forwards X-Forwarded-For", "10.0.0.5:1", []string{"X-Forwarded-For", "198.51.100.1"}, "198.51.100.1"},
		{"direct client", "192.0.2.77:5555", nil, "192.0.2.77"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			id := e.lesson(t)
			req := httptest.NewRequest("POST", "/api/v1/lessons/"+id+"/quizzes", nil)
			req.RemoteAddr = tt.remote
			for i := 0; i+1 < len(tt.headers); i += 2 {
				req.Header.Set(tt.headers[i], tt.headers[i+1])
			}
			e.router.ServeHTTP(httptest.NewRecorder(), req)
			if keys := e.limiter.Keys(); len(keys) != 1 || keys[0] != tt.want {
				t.Fatalf("rate limit keys = %v, want [%s]", keys, tt.want)
			}
		})
	}
}

func TestListQuizzesOfLesson(t *testing.T) {
	e := newEnv(t)
	id := e.lesson(t)
	empty := obj(t, e.do("GET", "/api/v1/lessons/"+id+"/quizzes", ""))
	if items, ok := empty["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("no quizzes must be an empty array, got %v", empty)
	}
	q1 := e.requestQuiz(t, id, `{"num_questions":3}`)
	e.waitStatus(t, q1, "ready")
	q2 := e.requestQuiz(t, id, `{"num_questions":4}`)
	e.waitStatus(t, q2, "ready")

	rec := e.do("GET", "/api/v1/lessons/"+id+"/quizzes", "")
	items := obj(t, rec)["items"].([]any)
	if rec.Code != 200 || len(items) != 2 || items[0].(map[string]any)["id"] != q2 {
		t.Fatalf("quizzes = %d %v; want newest (%s) first", rec.Code, items, q2)
	}
	first := items[0].(map[string]any)
	if first["status"] != "ready" || first["model"] != "fake/test" || first["question_count"] != float64(4) || len(first) != 5 {
		t.Fatalf("summary = %v", first)
	}
	wantError(t, e.do("GET", "/api/v1/lessons/00000000-0000-4000-8000-000000000000/quizzes", ""), 404, "not_found")
}

func TestGetQuizNeverLeaksAnswers(t *testing.T) {
	e := newEnv(t)
	id := e.requestQuiz(t, e.lesson(t), `{"num_questions":4}`)
	e.waitStatus(t, id, "ready")

	rec := e.do("GET", "/api/v1/quizzes/"+id, "")
	body := rec.Body.String()
	for _, secret := range []string{"correct_index", "explanation", "Explicación", "is_correct"} {
		if strings.Contains(body, secret) {
			t.Fatalf("GET /quizzes/{id} leaked %q:\n%s", secret, body)
		}
	}
	q := obj(t, rec)
	questions := q["questions"].([]any)
	if len(questions) != 4 || q["error"] != nil || q["model"] != "fake/test" {
		t.Fatalf("quiz = %v", q)
	}
	for i, raw := range questions {
		qu := raw.(map[string]any)
		if len(qu) != 4 || qu["position"] != float64(i) || len(qu["options"].([]any)) != 4 || qu["id"] == "" || qu["prompt"] == "" {
			t.Fatalf("question %d must be exactly {id, position, prompt, options}: %v", i, qu)
		}
	}
}

func TestGetQuizFailedHasErrorMessage(t *testing.T) {
	e := newEnv(t)
	e.gen.Fn = func(context.Context, app.GenerateInput) (app.GenerateOutput, error) {
		return app.GenerateOutput{}, errors.New("secret upstream detail")
	}
	id := e.requestQuiz(t, e.lesson(t), "")
	q := e.waitStatus(t, id, "failed")
	msg, _ := q["error"].(string)
	if msg != app.MsgGeneratorFailed || strings.Contains(msg, "secret") {
		t.Fatalf("error = %q; it must be the Spanish message without upstream details", msg)
	}
	if qs := q["questions"].([]any); len(qs) != 0 {
		t.Fatalf("a failed quiz has no questions, got %v", qs)
	}
}

func TestGetQuiz404(t *testing.T) {
	e := newEnv(t)
	wantError(t, e.do("GET", "/api/v1/quizzes/00000000-0000-4000-8000-000000000000", ""), 404, "not_found")
	wantError(t, e.do("GET", "/api/v1/quizzes/not-a-uuid", ""), 404, "not_found")
}

func (e *testEnv) readyQuiz(t *testing.T) map[string]any {
	t.Helper()
	return e.waitStatus(t, e.requestQuiz(t, e.lesson(t), `{"num_questions":3}`), "ready")
}

func answersBody(q map[string]any, pick func(i int) int) string {
	var parts []string
	for i, raw := range q["questions"].([]any) {
		parts = append(parts, fmt.Sprintf(`{"question_id":%q,"selected_index":%d}`, raw.(map[string]any)["id"], pick(i)))
	}
	return `{"answers":[` + strings.Join(parts, ",") + `]}`
}

func TestSubmitAttempt201(t *testing.T) {
	e := newEnv(t)
	q := e.readyQuiz(t)
	// apptest.ValidOutput makes question i's correct option i%4: answer 0 right, 1 right, 2 wrong.
	body := answersBody(q, func(i int) int { return []int{0, 1, 0}[i] })
	rec := e.do("POST", "/api/v1/quizzes/"+q["id"].(string)+"/attempts", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	a := obj(t, rec)
	if a["score"] != float64(2) || a["total"] != float64(3) || a["quiz_id"] != q["id"] || a["id"] == "" || len(a) != 6 {
		t.Fatalf("attempt = %v", a)
	}
	results := a["results"].([]any)
	if len(results) != 3 {
		t.Fatalf("results = %v", results)
	}
	r2 := results[2].(map[string]any)
	if r2["is_correct"] != false || r2["selected_index"] != float64(0) || r2["correct_index"] != float64(2) ||
		r2["explanation"] != "Explicación 3" || r2["prompt"] != "Pregunta 3" || len(r2) != 6 {
		t.Fatalf("result 2 = %v", r2)
	}
	if results[0].(map[string]any)["is_correct"] != true {
		t.Fatalf("result 0 should be correct: %v", results[0])
	}
}

func TestSubmitAttemptErrors(t *testing.T) {
	e := newEnv(t)
	q := e.readyQuiz(t)
	path := "/api/v1/quizzes/" + q["id"].(string) + "/attempts"
	ids := []string{}
	for _, raw := range q["questions"].([]any) {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}

	tests := []struct {
		name  string
		body  string
		field string
	}{
		{"no answers", `{"answers":[]}`, "answers"},
		{"answers missing", `{}`, "answers"},
		{"one question missing", fmt.Sprintf(`{"answers":[{"question_id":%q,"selected_index":0},{"question_id":%q,"selected_index":0}]}`, ids[0], ids[1]), "answers"},
		{"duplicate question", fmt.Sprintf(`{"answers":[{"question_id":%q,"selected_index":0},{"question_id":%q,"selected_index":1},{"question_id":%q,"selected_index":0}]}`, ids[0], ids[0], ids[1]), "answers[1].question_id"},
		{"unknown question", fmt.Sprintf(`{"answers":[{"question_id":%q,"selected_index":0},{"question_id":%q,"selected_index":0},{"question_id":"nope","selected_index":0}]}`, ids[0], ids[1]), "answers[2].question_id"},
		{"index out of range", answersBody(q, func(int) int { return 4 }), "answers[0].selected_index"},
		{"negative index", answersBody(q, func(int) int { return -1 }), "answers[0].selected_index"},
		{"selected_index missing is not silently 0", fmt.Sprintf(`{"answers":[{"question_id":%q},{"question_id":%q,"selected_index":0},{"question_id":%q,"selected_index":0}]}`, ids[0], ids[1], ids[2]), "answers[0].selected_index"},
		{"selected_index wrong type", fmt.Sprintf(`{"answers":[{"question_id":%q,"selected_index":"1"}]}`, ids[0]), ""},
		{"malformed JSON", `{"answers":`, ""},
		{"empty body", ``, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errObj := wantError(t, e.do("POST", path, tt.body), 422, "validation_error")
			if tt.field != "" {
				wantField(t, errObj, tt.field)
			}
		})
	}
	if e.mem.AttemptCount() != 0 {
		t.Fatalf("rejected attempts were stored: %d", e.mem.AttemptCount())
	}

	wantError(t, e.do("POST", "/api/v1/quizzes/00000000-0000-4000-8000-000000000000/attempts", `{"answers":[]}`), 404, "not_found")
	wantError(t, e.do("POST", "/api/v1/quizzes/not-a-uuid/attempts", `{"answers":[]}`), 404, "not_found")
}

func TestSubmitAttempt409WhenNotReady(t *testing.T) {
	e := newEnv(t)
	started := make(chan struct{})
	e.gen.Fn = func(ctx context.Context, _ app.GenerateInput) (app.GenerateOutput, error) {
		close(started)
		<-ctx.Done() // stays pending until the test ends and the service shuts down
		return app.GenerateOutput{}, ctx.Err()
	}
	pending := e.requestQuiz(t, e.lesson(t), "")
	<-started
	body := `{"answers":[{"question_id":"x","selected_index":0}]}`
	wantError(t, e.do("POST", "/api/v1/quizzes/"+pending+"/attempts", body), 409, "conflict")

	// A failed quiz is not ready either.
	failed := e.mem.AddQuiz(e.mem.AddLesson("Otra").ID, domain.StatusFailed, "falló")
	wantError(t, e.do("POST", "/api/v1/quizzes/"+failed.ID+"/attempts", body), 409, "conflict")
	if e.mem.AttemptCount() != 0 {
		t.Fatal("no attempt may be stored")
	}
}

func TestUnknownRoutesUseTheErrorShape(t *testing.T) {
	e := newEnv(t)
	for _, tc := range [][2]string{
		{"GET", "/nope"}, {"GET", "/api/v1/nope"}, {"GET", "/"}, {"DELETE", "/api/v1/lessons"},
		{"PUT", "/api/v1/lessons/00000000-0000-4000-8000-000000000000"}, {"GET", "/api/v1/lessons/"}, {"POST", "/api/v1/health"},
	} {
		wantError(t, e.do(tc[0], tc[1], ""), 404, "not_found")
	}
}

func TestOpenAPIAndDocsEndpoints(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/api/v1/openapi.yaml", "")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/yaml") ||
		!strings.Contains(rec.Body.String(), "openapi: 3.1") {
		t.Fatalf("openapi.yaml = %d %q\n%.200s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	rec = e.do("GET", "/api/docs", "")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("docs = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, want := range []string{"https://unpkg.com/swagger-ui-dist", "swagger-ui-bundle.js", "/api/v1/openapi.yaml"} {
		if !strings.Contains(body, want) {
			t.Errorf("docs page lacks %q", want)
		}
	}
}

func TestCORS(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		rec := newEnv(t).do("GET", "/api/v1/health", "", "Origin", "http://evil.test")
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("no CORS headers may be sent when CORS_ORIGINS is empty")
		}
	})
	t.Run("allowed origin", func(t *testing.T) {
		e := newEnv(t, "http://app.test", "http://other.test")
		rec := e.do("GET", "/api/v1/health", "", "Origin", "http://app.test")
		h := rec.Header()
		if h.Get("Access-Control-Allow-Origin") != "http://app.test" || !strings.Contains(h.Get("Vary"), "Origin") ||
			!strings.Contains(h.Get("Access-Control-Expose-Headers"), "Retry-After") {
			t.Fatalf("headers = %v; the frontend needs Retry-After exposed to read the 429 wait", h)
		}
	})
	t.Run("preflight", func(t *testing.T) {
		e := newEnv(t, "http://app.test")
		rec := e.do("OPTIONS", "/api/v1/lessons", "", "Origin", "http://app.test", "Access-Control-Request-Method", "POST")
		if rec.Code != 204 || !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "POST") ||
			!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "Content-Type") {
			t.Fatalf("preflight = %d %v", rec.Code, rec.Header())
		}
	})
	t.Run("other origin gets nothing", func(t *testing.T) {
		e := newEnv(t, "http://app.test")
		rec := e.do("GET", "/api/v1/health", "", "Origin", "http://evil.test")
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("a non-listed origin must not receive CORS headers")
		}
		rec = e.do("OPTIONS", "/api/v1/lessons", "", "Origin", "http://evil.test", "Access-Control-Request-Method", "POST")
		if rec.Code == 204 {
			t.Fatal("a preflight from a non-listed origin must not succeed")
		}
	})
}

type brokenLessons struct {
	app.LessonRepository
	panicWith any
	err       error
}

func (b brokenLessons) Get(context.Context, string) (domain.Lesson, error) {
	if b.panicWith != nil {
		panic(b.panicWith)
	}
	return domain.Lesson{}, b.err
}

func TestInternalErrorsDoNotLeakDetails(t *testing.T) {
	mem := apptest.NewMemory()
	for name, repo := range map[string]brokenLessons{
		"error": {LessonRepository: mem.Lessons, err: errors.New("dial tcp 10.1.2.3:5432: password authentication failed")},
		"panic": {LessonRepository: mem.Lessons, panicWith: "nil pointer at secret.go:42"},
	} {
		t.Run(name, func(t *testing.T) {
			svc := app.NewService(app.Deps{Lessons: repo, Quizzes: mem.Quizzes, Attempts: mem.Attempts,
				Generator: &apptest.Generator{}, Limiter: &apptest.Limiter{}}, app.Config{})
			defer func() { _ = svc.Shutdown(context.Background()) }()
			r := httpapi.NewRouter(svc, httpapi.Options{})
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/lessons/00000000-0000-4000-8000-000000000000", nil))
			wantError(t, rec, 500, "internal")
			for _, leak := range []string{"password", "10.1.2.3", "secret.go", "nil pointer"} {
				if strings.Contains(rec.Body.String(), leak) {
					t.Fatalf("500 body leaks %q: %s", leak, rec.Body.String())
				}
			}
		})
	}
}

// With WEB_DIR set, the API also serves the built frontend: real files as they
// are, client-side routes as index.html, and API paths keep the JSON 404.
func TestServesFrontendFromWebDir(t *testing.T) {
	root := t.TempDir()
	web := root + "/web"
	if err := os.MkdirAll(web+"/assets", 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(web+"/index.html", "<div id=\"root\"></div>")
	mustWrite(web+"/assets/app.js", "console.log('app')")
	mustWrite(root+"/secret.txt", "do-not-serve")

	e := newEnv(t)
	e.router = httpapi.NewRouter(e.svc, httpapi.Options{WebDir: web})

	if rec := e.do("GET", "/assets/app.js", ""); rec.Code != 200 || rec.Body.String() != "console.log('app')" {
		t.Errorf("asset: %d %q", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/", "/lecciones/123", "/cuestionarios/abc"} {
		rec := e.do("GET", p, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `id="root"`) {
			t.Errorf("GET %s: %d %q, want index.html", p, rec.Code, rec.Body.String())
		}
	}
	wantError(t, e.do("GET", "/api/v1/nope", ""), http.StatusNotFound, "not_found")
	wantError(t, e.do("POST", "/lecciones/123", ""), http.StatusNotFound, "not_found")
	if rec := e.do("GET", "/%2e%2e/secret.txt", ""); strings.Contains(rec.Body.String(), "do-not-serve") {
		t.Errorf("path traversal served a file outside WEB_DIR")
	}

	noWeb := newEnv(t)
	wantError(t, noWeb.do("GET", "/lecciones/123", ""), http.StatusNotFound, "not_found")
}
