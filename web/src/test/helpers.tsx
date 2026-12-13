import { act, render } from '@testing-library/react';
import { vi } from 'vitest';
import { MemoryRouter } from 'react-router';
import { App } from '../App';
import type { Lesson, Quiz, QuizSummary } from '../api';

export function jsonResponse(
  status: number,
  body: unknown,
  headers: Record<string, string> = {},
): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

export function errorResponse(
  status: number,
  code: string,
  message: string,
  extra: { fields?: Record<string, string>; headers?: Record<string, string> } = {},
): Response {
  const error: Record<string, unknown> = { code, message };
  if (extra.fields) error.fields = extra.fields;
  return jsonResponse(status, { error }, extra.headers);
}

export interface RecordedCall {
  method: string;
  path: string;
  body: unknown;
}

export type Handler = (call: RecordedCall) => Response | Promise<Response>;

/**
 * Replaces global fetch with a router keyed by "METHOD /path". A handler runs on every call, so
 * it must build a fresh Response each time. Unrouted requests answer 404 and show up in the UI.
 */
export function mockFetch(routes: Record<string, Handler>) {
  const calls: RecordedCall[] = [];
  const fn = vi.fn((input: string, init?: RequestInit) => {
    const call: RecordedCall = {
      method: init?.method ?? 'GET',
      path: input,
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
    };
    calls.push(call);
    const handler = routes[`${call.method} ${call.path}`];
    if (!handler) {
      return Promise.resolve(
        errorResponse(404, 'not_found', `Sin mock para ${call.method} ${call.path}`),
      );
    }
    return Promise.resolve(handler(call));
  });
  vi.stubGlobal('fetch', fn);
  return {
    fn,
    calls,
    count: (method: string, path: string) =>
      calls.filter((call) => call.method === method && call.path === path).length,
  };
}

/** Answers with each handler in turn; the last one repeats. */
export function sequence(...handlers: Handler[]): Handler {
  let index = 0;
  return (call) => {
    const handler = handlers[Math.min(index, handlers.length - 1)] as Handler;
    index += 1;
    return handler(call);
  };
}

export function renderApp(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  );
}

export function makeLesson(overrides: Partial<Lesson> = {}): Lesson {
  return {
    id: 'lesson-1',
    title: 'La fotosíntesis',
    content: 'Las plantas convierten la luz del sol en energía química dentro de sus cloroplastos.',
    created_at: '2026-12-01T10:00:00Z',
    ...overrides,
  };
}

export function makeQuizSummary(overrides: Partial<QuizSummary> = {}): QuizSummary {
  return {
    id: 'quiz-1',
    status: 'ready',
    model: 'fake/deterministic',
    question_count: 3,
    created_at: '2026-12-02T10:00:00Z',
    ...overrides,
  };
}

export function makeQuiz(overrides: Partial<Quiz> = {}): Quiz {
  return {
    id: 'quiz-1',
    lesson_id: 'lesson-1',
    status: 'ready',
    error: null,
    model: 'fake/deterministic',
    requested_questions: 3,
    created_at: '2026-12-02T10:00:00Z',
    questions: [
      { id: 'q1', position: 0, prompt: '¿Dónde ocurre la fotosíntesis?', options: ['Cloroplastos', 'Mitocondrias', 'Núcleo', 'Ribosomas'] },
      { id: 'q2', position: 1, prompt: '¿Qué fuente de energía usan las plantas?', options: ['Luz del sol', 'Calor del suelo', 'Viento', 'Sonido'] },
      { id: 'q3', position: 2, prompt: '¿Qué tipo de energía se produce?', options: ['Nuclear', 'Química', 'Eólica', 'Sonora'] },
    ],
    ...overrides,
  };
}

/**
 * Fake timers for the polling tests. Only setTimeout/clearTimeout are faked: the testing
 * library's own async helpers wait on real timers, so tests that use fake timers drive time
 * with `advance` and read the DOM with synchronous queries.
 */
export function useFakePollingTimers() {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
}

/** Lets pending fetch promises and React updates finish, without moving the fake clock. */
export async function settle() {
  for (let round = 0; round < 3; round += 1) {
    await act(async () => {
      await new Promise<void>((resolve) => setImmediate(resolve));
    });
  }
}

/** Moves the fake clock forward by `ms`, then lets the resulting work finish. */
export async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
  await settle();
}
