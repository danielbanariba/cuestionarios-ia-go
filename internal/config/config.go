// Package config parses the process environment into a typed Config.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Supported LLM providers.
const (
	ProviderOllama    = "ollama"
	ProviderAnthropic = "anthropic"
	ProviderFake      = "fake"
)

// Config is the validated runtime configuration.
type Config struct {
	Port             int
	HTTPAddr         string // listen address; HTTP_ADDR, else ":" + PORT
	WebDir           string // built frontend to serve; empty means API only
	DatabaseURL      string
	RedisURL         string // empty means in-memory rate limiter
	RateLimitPerHour int
	LLMProvider      string
	OllamaURL        string
	OllamaModel      string
	AnthropicModel   string
	LLMTimeout       time.Duration
	LLMMaxConcurrent int
	CORSOrigins      []string
}

// Load reads the configuration through getenv (os.Getenv in production). All
// problems are reported together.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	integer := func(key string, def, min, max int) int {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			return def
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < min || n > max {
			errs = append(errs, fmt.Errorf("%s must be an integer between %d and %d, got %q", key, min, max, raw))
			return def
		}
		return n
	}

	c := Config{
		Port:             integer("PORT", 8080, 1, 65535),
		DatabaseURL:      str("DATABASE_URL", ""),
		RedisURL:         str("REDIS_URL", ""),
		RateLimitPerHour: integer("RATE_LIMIT_PER_HOUR", 5, 1, 1_000_000),
		LLMProvider:      strings.ToLower(str("LLM_PROVIDER", ProviderFake)),
		OllamaURL:        str("OLLAMA_URL", "http://127.0.0.1:11434"),
		OllamaModel:      str("OLLAMA_MODEL", "qwen3.6:27b"),
		AnthropicModel:   str("ANTHROPIC_MODEL", "claude-opus-5-5"),
		LLMMaxConcurrent: integer("LLM_MAX_CONCURRENCY", 1, 1, 64),
	}
	c.HTTPAddr = str("HTTP_ADDR", ":"+strconv.Itoa(c.Port))
	c.WebDir = str("WEB_DIR", "")
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	switch c.LLMProvider {
	case ProviderOllama, ProviderAnthropic, ProviderFake:
	default:
		errs = append(errs, fmt.Errorf("LLM_PROVIDER must be one of ollama, anthropic, fake; got %q", c.LLMProvider))
	}

	c.LLMTimeout = 180 * time.Second
	if raw := strings.TrimSpace(getenv("LLM_TIMEOUT")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("LLM_TIMEOUT must be a positive duration such as 180s, got %q", raw))
		} else {
			c.LLMTimeout = d
		}
	}

	for _, o := range strings.Split(getenv("CORS_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}
