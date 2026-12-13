import { useEffect, useRef } from 'react';
import { ApiError, getQuiz, type Quiz } from './api';

export const POLL_INTERVAL_MS = 2000;
const MAX_CONSECUTIVE_FAILURES = 3;

function toError(value: unknown): Error {
  return value instanceof Error ? value : new Error(String(value));
}

/**
 * Polls GET /quizzes/{id} every 2 s while the quiz is `pending`. Passing `null` disables it.
 * It stops on the first non-pending status, after repeated failures, on a 404 and on unmount.
 * `onUpdate` receives every successful response (pending ones included).
 */
export function useQuizPolling(
  quizId: string | null,
  onUpdate: (quiz: Quiz) => void,
  onError: (error: Error) => void,
): void {
  const handlers = useRef({ onUpdate, onError });
  useEffect(() => {
    handlers.current = { onUpdate, onError };
  });

  useEffect(() => {
    if (quizId === null) return;

    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let failures = 0;

    const schedule = () => {
      timer = setTimeout(tick, POLL_INTERVAL_MS);
    };

    // Each request starts only after the previous one finished, so slow responses never overlap.
    const tick = async () => {
      let quiz: Quiz;
      try {
        quiz = await getQuiz(quizId, controller.signal);
      } catch (error) {
        if (controller.signal.aborted) return;
        failures += 1;
        const gone = error instanceof ApiError && error.status === 404;
        if (gone || failures >= MAX_CONSECUTIVE_FAILURES) {
          handlers.current.onError(toError(error));
          return;
        }
        schedule();
        return;
      }
      if (controller.signal.aborted) return;
      failures = 0;
      handlers.current.onUpdate(quiz);
      if (quiz.status === 'pending') schedule();
    };

    schedule();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [quizId]);
}
