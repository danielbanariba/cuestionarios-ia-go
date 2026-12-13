package seed_test

import (
	"context"
	"testing"
	"unicode/utf8"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app/apptest"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/seed"
)

func TestSeedLessonsMeetTheSpec(t *testing.T) {
	wantTitles := []string{
		"Concurrencia en Go: goroutines y canales",
		"Índices en PostgreSQL",
		"Arquitectura hexagonal (puertos y adaptadores)",
	}
	lessons := seed.Lessons()
	if len(lessons) != len(wantTitles) {
		t.Fatalf("lessons = %d, want %d", len(lessons), len(wantTitles))
	}
	for i, l := range lessons {
		if l.Title != wantTitles[i] {
			t.Errorf("title %d = %q, want %q", i, l.Title, wantTitles[i])
		}
		n := utf8.RuneCountInString(l.Content)
		if n < 600 || n > 1500 {
			t.Errorf("%q has %d characters, want 600 to 1500", l.Title, n)
		}
		if _, err := domain.NewLesson(l.Title, l.Content); err != nil {
			t.Errorf("%q fails domain validation: %v", l.Title, err)
		}
	}
}

func TestRunSeedsOnlyAnEmptyTable(t *testing.T) {
	mem := apptest.NewMemory()
	ctx := context.Background()

	n, err := seed.Run(ctx, mem.Lessons)
	if err != nil || n != 3 {
		t.Fatalf("first Run = %d, %v; want 3", n, err)
	}
	n, err = seed.Run(ctx, mem.Lessons)
	if err != nil || n != 0 {
		t.Fatalf("second Run = %d, %v; want 0 so restarts do not duplicate the lessons", n, err)
	}
	if _, total, _ := mem.Lessons.List(ctx, 10, 0); total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}

	// A database that already has the user's own lessons is not touched.
	other := apptest.NewMemory()
	other.AddLesson("Mi lección")
	if n, err := seed.Run(ctx, other.Lessons); err != nil || n != 0 {
		t.Fatalf("Run on a non-empty table = %d, %v; want 0", n, err)
	}
}
