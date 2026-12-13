package config_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/config"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := config.Load(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		Port: 8080, HTTPAddr: ":8080", DatabaseURL: "postgres://x", RateLimitPerHour: 5, LLMProvider: "fake",
		OllamaURL: "http://127.0.0.1:11434", OllamaModel: "qwen3.6:27b", AnthropicModel: "claude-opus-5-5",
		LLMTimeout: 180 * time.Second, LLMMaxConcurrent: 1,
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("defaults differ from SPEC.md:\n got %+v\nwant %+v", c, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := config.Load(env(map[string]string{
		"DATABASE_URL": "postgres://x", "PORT": "9000", "REDIS_URL": "redis://r:6379/0",
		"RATE_LIMIT_PER_HOUR": "12", "LLM_PROVIDER": "Anthropic", "LLM_TIMEOUT": "2m",
		"LLM_MAX_CONCURRENCY": "3", "CORS_ORIGINS": " http://a.test , ,http://b.test",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 9000 || c.RedisURL != "redis://r:6379/0" || c.RateLimitPerHour != 12 ||
		c.LLMProvider != "anthropic" || c.LLMTimeout != 2*time.Minute || c.LLMMaxConcurrent != 3 {
		t.Fatalf("overrides not applied: %+v", c)
	}
	if !reflect.DeepEqual(c.CORSOrigins, []string{"http://a.test", "http://b.test"}) {
		t.Fatalf("CORSOrigins = %q, want trimmed non-empty entries", c.CORSOrigins)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"PORT": "70000", "RATE_LIMIT_PER_HOUR": "0", "LLM_PROVIDER": "gpt", "LLM_TIMEOUT": "soon", "LLM_MAX_CONCURRENCY": "x",
	}))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, key := range []string{"DATABASE_URL", "PORT", "RATE_LIMIT_PER_HOUR", "LLM_PROVIDER", "LLM_TIMEOUT", "LLM_MAX_CONCURRENCY"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error does not mention %s: %v", key, err)
		}
	}
}

func TestLoadRejectsNonPositiveTimeout(t *testing.T) {
	for _, v := range []string{"0s", "-5s"} {
		if _, err := config.Load(env(map[string]string{"DATABASE_URL": "x", "LLM_TIMEOUT": v})); err == nil {
			t.Errorf("LLM_TIMEOUT=%s must be rejected: a zero timeout would fail every generation", v)
		}
	}
}

// The container binds to loopback through HTTP_ADDR; if it were ignored the API
// would listen on every interface of the host.
func TestLoadHTTPAddrAndWebDir(t *testing.T) {
	c, err := config.Load(env(map[string]string{"DATABASE_URL": "x", "PORT": "9000"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":9000" {
		t.Errorf("HTTPAddr = %q, want :9000 derived from PORT", c.HTTPAddr)
	}
	c, err = config.Load(env(map[string]string{
		"DATABASE_URL": "x", "PORT": "9000", "HTTP_ADDR": " 127.0.0.1:3022 ", "WEB_DIR": " /app/web ",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != "127.0.0.1:3022" || c.WebDir != "/app/web" {
		t.Errorf("HTTPAddr=%q WebDir=%q, want HTTP_ADDR to win over PORT and both trimmed", c.HTTPAddr, c.WebDir)
	}
}
