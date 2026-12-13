package httpapi_test

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

const docsPath = "../../../docs/openapi.yaml"

func TestEmbeddedOpenAPIMatchesDocs(t *testing.T) {
	docs, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(docs) != string(embedded) {
		t.Fatal("internal/adapters/httpapi/openapi.yaml differs from docs/openapi.yaml; " +
			"docs/openapi.yaml is the source of truth: run `cp docs/openapi.yaml internal/adapters/httpapi/openapi.yaml`")
	}
}

// specResponses is the API table of SPEC.md: every status each operation may answer
// with, besides 500 which every operation can produce.
var specResponses = map[string][]string{
	"GET /health":                 {"200"},
	"POST /lessons":               {"201", "413", "422"},
	"GET /lessons":                {"200", "422"},
	"GET /lessons/{id}":           {"200", "404", "422"},
	"POST /lessons/{id}/quizzes":  {"202", "404", "413", "422", "429"},
	"GET /lessons/{id}/quizzes":   {"200", "404"},
	"GET /quizzes/{id}":           {"200", "404"},
	"POST /quizzes/{id}/attempts": {"201", "404", "409", "413", "422"},
	"GET /openapi.yaml":           {"200"},
}

func TestOpenAPIDocumentsEveryRouteAndStatus(t *testing.T) {
	raw, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("docs/openapi.yaml is not valid YAML: %v", err)
	}
	if v, _ := doc["openapi"].(string); !strings.HasPrefix(v, "3.1") {
		t.Fatalf("openapi = %q, want 3.1.x", v)
	}

	// Every registered API route is documented, and the other way round.
	registered := map[string]bool{}
	for _, r := range newEnv(t).router.Routes() {
		if !strings.HasPrefix(r.Path, "/api/v1/") {
			continue
		}
		path := regexp.MustCompile(`:(\w+)`).ReplaceAllString(strings.TrimPrefix(r.Path, "/api/v1"), "{$1}")
		registered[r.Method+" "+path] = true
	}
	documented := map[string]map[string]any{}
	for path, item := range doc["paths"].(map[string]any) {
		for method, op := range item.(map[string]any) {
			if m := strings.ToUpper(method); m == "GET" || m == "POST" || m == "PUT" || m == "PATCH" || m == "DELETE" {
				documented[m+" "+path] = op.(map[string]any)
			}
		}
	}
	for key := range registered {
		if documented[key] == nil {
			t.Errorf("route %s is not documented in docs/openapi.yaml", key)
		}
	}
	for key := range documented {
		if !registered[key] {
			t.Errorf("docs/openapi.yaml documents %s, which the router does not serve", key)
		}
	}

	// Statuses per operation match SPEC.md.
	for key, want := range specResponses {
		op := documented[key]
		if op == nil {
			t.Errorf("spec operation %s missing", key)
			continue
		}
		var got []string
		for status := range op["responses"].(map[string]any) {
			got = append(got, status)
		}
		if key != "GET /health" && key != "GET /openapi.yaml" {
			want = append(append([]string(nil), want...), "500") // every database-backed operation can fail
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s documents statuses %v, SPEC.md says %v", key, got, want)
		}
	}

	// The error code enum lists every code of SPEC.md.
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	enum := schemas["ErrorCode"].(map[string]any)["enum"].([]any)
	var codes []string
	for _, c := range enum {
		codes = append(codes, c.(string))
	}
	sort.Strings(codes)
	if got := strings.Join(codes, ","); got != "conflict,internal,not_found,rate_limited,validation_error" {
		t.Errorf("ErrorCode enum = %s", got)
	}
	for _, name := range []string{"Lesson", "LessonSummary", "QuizSummary", "Quiz", "Attempt", "Error"} {
		if schemas[name] == nil {
			t.Errorf("schema %s missing", name)
		}
	}
	// The learner-facing question schema must never describe the answer.
	props := schemas["QuizQuestion"].(map[string]any)["properties"].(map[string]any)
	for _, forbidden := range []string{"correct_index", "explanation"} {
		if _, ok := props[forbidden]; ok {
			t.Errorf("QuizQuestion documents %q, which the API never returns", forbidden)
		}
	}
}
