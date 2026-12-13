import { describe, expect, it, vi } from 'vitest';
import { ApiError, createLesson, createQuiz, getLesson, getQuiz, listLessons } from './api';
import { errorResponse, jsonResponse, mockFetch } from './test/helpers';

async function catchError(promise: Promise<unknown>): Promise<ApiError> {
  try {
    await promise;
  } catch (error) {
    expect(error).toBeInstanceOf(ApiError);
    return error as ApiError;
  }
  throw new Error('expected the promise to reject');
}

describe('api client errors', () => {
  it('maps a 422 Error body to code, message, status and fields', async () => {
    // Catches: field errors being dropped, so the form could not show them under each input.
    mockFetch({
      'POST /api/v1/lessons': () =>
        errorResponse(422, 'validation_error', 'Datos inválidos.', {
          fields: { title: 'El título es muy corto.', content: 'El contenido es muy corto.' },
        }),
    });

    const error = await catchError(createLesson({ title: 'a', content: 'b' }));

    expect(error.status).toBe(422);
    expect(error.code).toBe('validation_error');
    expect(error.message).toBe('Datos inválidos.');
    expect(error.fields).toEqual({
      title: 'El título es muy corto.',
      content: 'El contenido es muy corto.',
    });
    expect(error.retryAfterSeconds).toBeUndefined();
  });

  it('maps 429 with Retry-After: 1800 to retryAfterSeconds 1800', async () => {
    // Catches: the header being ignored, which would make the "N minutos" message impossible.
    mockFetch({
      'POST /api/v1/lessons/L1/quizzes': () =>
        errorResponse(429, 'rate_limited', 'Demasiadas solicitudes.', {
          headers: { 'Retry-After': '1800' },
        }),
    });

    const error = await catchError(createQuiz('L1', 5));

    expect(error.status).toBe(429);
    expect(error.code).toBe('rate_limited');
    expect(error.retryAfterSeconds).toBe(1800);
  });

  it('leaves retryAfterSeconds undefined for a missing or non-numeric Retry-After', async () => {
    // Catches: NaN or 0 leaking into the minutes calculation.
    mockFetch({
      'GET /api/v1/lessons/missing': () => errorResponse(404, 'not_found', 'No existe.'),
      'GET /api/v1/lessons/odd': () =>
        errorResponse(429, 'rate_limited', 'Límite.', { headers: { 'Retry-After': 'soon' } }),
    });

    expect((await catchError(getLesson('missing'))).retryAfterSeconds).toBeUndefined();
    expect((await catchError(getLesson('odd'))).retryAfterSeconds).toBeUndefined();
  });

  it('throws a typed error for a non-JSON 500 without leaking the raw body', async () => {
    // Catches: JSON.parse failing with a SyntaxError, or an HTML error page reaching the UI.
    mockFetch({
      'GET /api/v1/quizzes/Q1': () =>
        new Response('<html>Bad Gateway</html>', {
          status: 500,
          headers: { 'Content-Type': 'text/html' },
        }),
    });

    const error = await catchError(getQuiz('Q1'));

    expect(error.status).toBe(500);
    expect(error.code).toBe('internal');
    expect(error.message).not.toContain('<html>');
    expect(error.message).not.toBe('');
    expect(error.fields).toBeUndefined();
  });

  it('throws when a successful response is not JSON', async () => {
    // Catches: an HTML page served with 200 (for example by a proxy) being used as data.
    mockFetch({
      'GET /api/v1/quizzes/Q1': () => new Response('<html></html>', { status: 200 }),
    });

    const error = await catchError(getQuiz('Q1'));

    expect(error.code).toBe('invalid_response');
  });

  it('turns a rejected fetch into a network ApiError with status 0', async () => {
    // Catches: raw TypeError("Failed to fetch") escaping to pages that only handle ApiError.
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));

    const error = await catchError(getQuiz('Q1'));

    expect(error.status).toBe(0);
    expect(error.code).toBe('network');
  });

  it('rethrows an abort as-is instead of reporting a network error', async () => {
    // Catches: navigating away showing a "no se pudo conectar" error for a cancelled request.
    const abort = new DOMException('Aborted', 'AbortError');
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(abort));

    await expect(getQuiz('Q1')).rejects.toBe(abort);
  });
});

describe('api client requests', () => {
  it('sends JSON bodies to the right method and path and returns the parsed body', async () => {
    // Catches: a wrong path, method, content type or body shape against the API contract.
    const quiz = { id: 'Q1', status: 'pending' };
    const api = mockFetch({
      'POST /api/v1/lessons/L1/quizzes': () => jsonResponse(202, quiz),
    });

    const result = await createQuiz('L1', 7);

    expect(result).toEqual(quiz);
    const [url, init] = api.fn.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/api/v1/lessons/L1/quizzes');
    expect(init.method).toBe('POST');
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
    expect(api.calls[0]?.body).toEqual({ num_questions: 7 });
  });

  it('puts limit and offset in the query string', async () => {
    // Catches: pagination parameters not reaching the API.
    const api = mockFetch({
      'GET /api/v1/lessons?limit=20&offset=40': () => jsonResponse(200, { items: [], total: 0 }),
    });

    await listLessons({ limit: 20, offset: 40 });

    expect(api.count('GET', '/api/v1/lessons?limit=20&offset=40')).toBe(1);
  });
});
