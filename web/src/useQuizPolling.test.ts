import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import {
  advance,
  errorResponse,
  jsonResponse,
  makeQuiz,
  mockFetch,
  sequence,
  useFakePollingTimers,
} from './test/helpers';
import { useQuizPolling } from './useQuizPolling';

const PATH = '/api/v1/quizzes/Q1';

describe('useQuizPolling', () => {
  it('stops by itself after the first non-pending status, even if the caller keeps the id', async () => {
    // Catches: relying on the page to drop the id; a consumer that forgets would poll forever.
    const api = mockFetch({
      [`GET ${PATH}`]: sequence(
        () => jsonResponse(200, makeQuiz({ id: 'Q1', status: 'pending', questions: [] })),
        () => jsonResponse(200, makeQuiz({ id: 'Q1', status: 'ready' })),
      ),
    });
    useFakePollingTimers();
    const onUpdate = vi.fn();
    renderHook(() => useQuizPolling('Q1', onUpdate, vi.fn()));

    await advance(2000);
    await advance(2000);
    await advance(20_000);

    expect(api.count('GET', PATH)).toBe(2);
    expect(onUpdate).toHaveBeenCalledTimes(2);
  });

  it('does not poll at all while the id is null', async () => {
    // Catches: polling "null" or an unrelated quiz when nothing is pending.
    const api = mockFetch({});
    useFakePollingTimers();
    renderHook(() => useQuizPolling(null, vi.fn(), vi.fn()));

    await advance(20_000);

    expect(api.fn).not.toHaveBeenCalled();
  });

  it('reports a 404 immediately instead of retrying a quiz that no longer exists', async () => {
    // Catches: hammering the API for a deleted quiz.
    const api = mockFetch({
      [`GET ${PATH}`]: () => errorResponse(404, 'not_found', 'El cuestionario no existe.'),
    });
    useFakePollingTimers();
    const onError = vi.fn();
    renderHook(() => useQuizPolling('Q1', vi.fn(), onError));

    await advance(2000);
    await advance(20_000);

    expect(api.count('GET', PATH)).toBe(1);
    expect(onError).toHaveBeenCalledTimes(1);
    expect(onError.mock.calls[0]?.[0].message).toBe('El cuestionario no existe.');
  });

  it('survives a transient failure and keeps polling', async () => {
    // Catches: one network blip during a 90 s generation abandoning the poll.
    const api = mockFetch({
      [`GET ${PATH}`]: sequence(
        () => errorResponse(500, 'internal', 'Error interno.'),
        () => jsonResponse(200, makeQuiz({ id: 'Q1', status: 'ready' })),
      ),
    });
    useFakePollingTimers();
    const onUpdate = vi.fn();
    const onError = vi.fn();
    renderHook(() => useQuizPolling('Q1', onUpdate, onError));

    await advance(2000);
    await advance(2000);

    expect(api.count('GET', PATH)).toBe(2);
    expect(onError).not.toHaveBeenCalled();
    expect(onUpdate).toHaveBeenCalledTimes(1);
  });
});
