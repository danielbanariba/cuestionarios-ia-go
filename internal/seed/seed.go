package seed

import (
	"context"
	"fmt"

	"github.com/danielbanariba/cuestionarios-ia-go/internal/app"
	"github.com/danielbanariba/cuestionarios-ia-go/internal/domain"
)

// Run inserts the demo lessons when the lessons table is empty and returns how
// many it inserted. A non-empty table is left untouched, so Run is safe to call on
// every start.
func Run(ctx context.Context, lessons app.LessonRepository) (int, error) {
	_, total, err := lessons.List(ctx, 1, 0)
	if err != nil {
		return 0, fmt.Errorf("count lessons: %w", err)
	}
	if total > 0 {
		return 0, nil
	}
	inserted := 0
	for _, l := range Lessons() {
		lesson, err := domain.NewLesson(l.Title, l.Content)
		if err != nil {
			return inserted, fmt.Errorf("seed lesson %q: %w", l.Title, err)
		}
		if _, err := lessons.Create(ctx, lesson); err != nil {
			return inserted, fmt.Errorf("insert seed lesson %q: %w", l.Title, err)
		}
		inserted++
	}
	return inserted, nil
}
