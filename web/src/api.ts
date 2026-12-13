// Typed client for the /api/v1 HTTP API. Every page goes through this module.

const BASE = '/api/v1';

export const GENERIC_ERROR_MESSAGE = 'Ocurrió un error inesperado. Intenta de nuevo.';
export const NETWORK_ERROR_MESSAGE =
  'No se pudo conectar con el servidor. Revisa tu conexión e intenta de nuevo.';

export type FieldErrors = Record<string, string>;

export type QuizStatus = 'pending' | 'ready' | 'failed';

export interface Lesson {
  id: string;
  title: string;
  content: string;
  created_at: string;
}

export interface LessonSummary {
  id: string;
  title: string;
  created_at: string;
  quiz_count: number;
}

export interface QuizSummary {
  id: string;
  status: QuizStatus;
  model: string;
  question_count: number;
  created_at: string;
}

export interface QuizQuestion {
  id: string;
  position: number;
  prompt: string;
  options: string[];
}

export interface Quiz {
  id: string;
  lesson_id: string;
  status: QuizStatus;
  error: string | null;
  model: string;
  requested_questions: number;
  created_at: string;
  questions: QuizQuestion[];
}

export interface AnswerInput {
  question_id: string;
  selected_index: number;
}

export interface AttemptResult {
  question_id: string;
  prompt: string;
  selected_index: number;
  correct_index: number;
  is_correct: boolean;
  explanation: string;
}

export interface Attempt {
  id: string;
  quiz_id: string;
  score: number;
  total: number;
  created_at: string;
  results: AttemptResult[];
}

export interface ApiErrorInit {
  status: number;
  code: string;
  message: string;
  fields?: FieldErrors;
  retryAfterSeconds?: number;
}

/** Error raised for every failed API call (HTTP error, network failure or unreadable body). */
export class ApiError extends Error {
  /** HTTP status, or 0 when the server could not be reached. */
  readonly status: number;
  /** `code` from the Error shape (or `network`, `internal`, `invalid_response`, `unknown`). */
  readonly code: string;
  readonly fields?: FieldErrors;
  readonly retryAfterSeconds?: number;

  constructor(init: ApiErrorInit) {
    super(init.message);
    this.name = 'ApiError';
    this.status = init.status;
    this.code = init.code;
    this.fields = init.fields;
    this.retryAfterSeconds = init.retryAfterSeconds;
  }
}

/** Message safe to show to the user for any thrown value. */
export function errorMessage(error: unknown): string {
  return error instanceof Error && error.message !== '' ? error.message : GENERIC_ERROR_MESSAGE;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isAbortError(error: unknown): boolean {
  // Duck-typed: DOMException is not always an `instanceof Error` (other realms, jsdom).
  return isRecord(error) && error.name === 'AbortError';
}

function parseFields(value: unknown): FieldErrors | undefined {
  if (!isRecord(value)) return undefined;
  const fields: FieldErrors = {};
  for (const [key, message] of Object.entries(value)) {
    if (typeof message === 'string') fields[key] = message;
  }
  return Object.keys(fields).length > 0 ? fields : undefined;
}

function parseErrorBody(body: unknown) {
  if (!isRecord(body) || !isRecord(body.error)) return null;
  const { code, message, fields } = body.error;
  if (typeof code !== 'string' || typeof message !== 'string') return null;
  return { code, message, fields: parseFields(fields) };
}

/** Retry-After in seconds; the API only sends the delta-seconds form. */
function parseRetryAfter(value: string | null): number | undefined {
  if (value === null) return undefined;
  const trimmed = value.trim();
  return /^\d+$/.test(trimmed) ? Number(trimmed) : undefined;
}

interface RequestOptions {
  body?: unknown;
  signal?: AbortSignal;
}

async function request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
  const { body, signal } = options;
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';

  let response: Response;
  let text: string;
  try {
    response = await fetch(`${BASE}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
    text = await response.text();
  } catch (cause) {
    if (isAbortError(cause)) throw cause;
    throw new ApiError({ status: 0, code: 'network', message: NETWORK_ERROR_MESSAGE });
  }

  let payload: unknown;
  let isJson = true;
  try {
    payload = JSON.parse(text);
  } catch {
    isJson = false;
  }

  if (!response.ok) {
    const info = isJson ? parseErrorBody(payload) : null;
    throw new ApiError({
      status: response.status,
      code: info?.code ?? (response.status >= 500 ? 'internal' : 'unknown'),
      message: info?.message ?? GENERIC_ERROR_MESSAGE,
      fields: info?.fields,
      retryAfterSeconds: parseRetryAfter(response.headers.get('Retry-After')),
    });
  }

  if (!isJson) {
    throw new ApiError({
      status: response.status,
      code: 'invalid_response',
      message: GENERIC_ERROR_MESSAGE,
    });
  }
  return payload as T;
}

export function listLessons(
  params: { limit?: number; offset?: number } = {},
  signal?: AbortSignal,
): Promise<{ items: LessonSummary[]; total: number }> {
  const query = new URLSearchParams();
  if (params.limit !== undefined) query.set('limit', String(params.limit));
  if (params.offset !== undefined) query.set('offset', String(params.offset));
  const suffix = query.size > 0 ? `?${query.toString()}` : '';
  return request('GET', `/lessons${suffix}`, { signal });
}

export function createLesson(input: { title: string; content: string }): Promise<Lesson> {
  return request('POST', '/lessons', { body: input });
}

export function getLesson(id: string, signal?: AbortSignal): Promise<Lesson> {
  return request('GET', `/lessons/${encodeURIComponent(id)}`, { signal });
}

export function createQuiz(lessonId: string, numQuestions: number): Promise<Quiz> {
  return request('POST', `/lessons/${encodeURIComponent(lessonId)}/quizzes`, {
    body: { num_questions: numQuestions },
  });
}

export function listQuizzes(
  lessonId: string,
  signal?: AbortSignal,
): Promise<{ items: QuizSummary[] }> {
  return request('GET', `/lessons/${encodeURIComponent(lessonId)}/quizzes`, { signal });
}

export function getQuiz(id: string, signal?: AbortSignal): Promise<Quiz> {
  return request('GET', `/quizzes/${encodeURIComponent(id)}`, { signal });
}

export function submitAttempt(quizId: string, answers: AnswerInput[]): Promise<Attempt> {
  return request('POST', `/quizzes/${encodeURIComponent(quizId)}/attempts`, {
    body: { answers },
  });
}
