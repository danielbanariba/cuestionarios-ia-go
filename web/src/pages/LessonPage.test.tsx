import { act, fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import {
  advance,
  errorResponse,
  jsonResponse,
  makeLesson,
  makeQuiz,
  makeQuizSummary,
  mockFetch,
  renderApp,
  sequence,
  settle,
  useFakePollingTimers,
  type Handler,
} from '../test/helpers';

const GENERATING_TEXT = 'Generando con IA… puede tardar un par de minutos';
const QUIZ_PATH = '/api/v1/quizzes/quiz-new';

function lessonRoutes(
  extra: Record<string, Handler> = {},
  quizzes: ReturnType<typeof makeQuizSummary>[] = [],
): Record<string, Handler> {
  return {
    'GET /api/v1/lessons/lesson-1': () => jsonResponse(200, makeLesson()),
    'GET /api/v1/lessons/lesson-1/quizzes': () => jsonResponse(200, { items: quizzes }),
    ...extra,
  };
}

const pendingQuiz = () => makeQuiz({ id: 'quiz-new', status: 'pending', questions: [] });
const pendingResponse: Handler = () => jsonResponse(200, pendingQuiz());
const createdResponse: Handler = () => jsonResponse(202, pendingQuiz());

/** Renders the lesson page with fake timers on and clicks "Generar cuestionario". */
async function renderAndGenerate(routes: Record<string, Handler>) {
  const api = mockFetch(routes);
  useFakePollingTimers();
  let view!: ReturnType<typeof renderApp>;
  await act(async () => {
    view = renderApp('/lecciones/lesson-1');
  });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Generar cuestionario' }));
  await settle();
  return { api, view };
}

describe('lesson page', () => {
  it('shows the lesson content and its quizzes with their status', async () => {
    // Catches: the page not loading the lesson or the quiz list from the API.
    mockFetch(
      lessonRoutes({}, [
        makeQuizSummary({ id: 'quiz-a', status: 'ready', question_count: 3 }),
        makeQuizSummary({ id: 'quiz-b', status: 'failed', question_count: 0, model: '' }),
      ]),
    );

    renderApp('/lecciones/lesson-1');

    expect(await screen.findByRole('heading', { name: 'La fotosíntesis' })).toBeInTheDocument();
    expect(screen.getByText(/Las plantas convierten la luz del sol/)).toBeInTheDocument();
    const links = screen.getAllByRole('link', { name: /Cuestionario del/ });
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      '/cuestionarios/quiz-a',
      '/cuestionarios/quiz-b',
    ]);
    expect(screen.getByText('Listo')).toBeInTheDocument();
    expect(screen.getByText('Falló')).toBeInTheDocument();
  });

  it('shows the API message when the lesson does not exist', async () => {
    // Catches: a 404 leaving the user on an endless "Cargando…".
    mockFetch({
      'GET /api/v1/lessons/lesson-1': () => errorResponse(404, 'not_found', 'La lección no existe.'),
      'GET /api/v1/lessons/lesson-1/quizzes': () =>
        errorResponse(404, 'not_found', 'La lección no existe.'),
    });

    renderApp('/lecciones/lesson-1');

    expect(await screen.findByRole('alert')).toHaveTextContent('La lección no existe.');
  });
});

describe('generating a quiz', () => {
  it('sends the chosen number of questions', async () => {
    // Catches: the selector being ignored and the API default (5) always used.
    const api = mockFetch(lessonRoutes({ 'POST /api/v1/lessons/lesson-1/quizzes': createdResponse }));
    const user = userEvent.setup();
    renderApp('/lecciones/lesson-1');

    await user.selectOptions(await screen.findByLabelText('Número de preguntas'), '7');
    await user.click(screen.getByRole('button', { name: 'Generar cuestionario' }));

    expect(await screen.findByText(GENERATING_TEXT)).toBeInTheDocument();
    const post = api.calls.find((call) => call.method === 'POST');
    expect(post?.body).toEqual({ num_questions: 7 });
  });

  it('shows the rate limit message with minutes computed from Retry-After', async () => {
    // Catches: a generic error instead of the limit message, or seconds shown as minutes.
    mockFetch(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': () =>
          errorResponse(429, 'rate_limited', 'Demasiadas solicitudes.', {
            headers: { 'Retry-After': '1800' },
          }),
      }),
    );
    const user = userEvent.setup();
    renderApp('/lecciones/lesson-1');

    await user.click(await screen.findByRole('button', { name: 'Generar cuestionario' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 30 minutos.',
    );
    expect(screen.queryByText(GENERATING_TEXT)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generar cuestionario' })).toBeEnabled();
  });

  it('polls every 2 s while pending and stops once the quiz is ready', async () => {
    // Catches: no polling, a wrong interval, and polling that never stops after "ready".
    const api = await renderAndGenerate(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': createdResponse,
        [`GET ${QUIZ_PATH}`]: sequence(
          pendingResponse,
          pendingResponse,
          () => jsonResponse(200, makeQuiz({ id: 'quiz-new', status: 'ready', model: 'fake/x' })),
        ),
      }),
    ).then((result) => result.api);

    expect(screen.getByText(GENERATING_TEXT)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generar cuestionario' })).toBeDisabled();
    expect(api.count('GET', QUIZ_PATH)).toBe(0);

    await advance(1999);
    expect(api.count('GET', QUIZ_PATH)).toBe(0);
    await advance(1);
    expect(api.count('GET', QUIZ_PATH)).toBe(1);

    await advance(1999);
    expect(api.count('GET', QUIZ_PATH)).toBe(1);
    await advance(1);
    expect(api.count('GET', QUIZ_PATH)).toBe(2);
    expect(screen.getByText(GENERATING_TEXT)).toBeInTheDocument();

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);
    expect(screen.queryByText(GENERATING_TEXT)).not.toBeInTheDocument();
    expect(screen.getByText('Listo')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generar cuestionario' })).toBeEnabled();

    await advance(20_000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);
  });

  it('stops polling on failed and shows the error of the quiz', async () => {
    // Catches: polling forever on failed, or hiding why the generation failed.
    const api = await renderAndGenerate(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': createdResponse,
        [`GET ${QUIZ_PATH}`]: sequence(pendingResponse, () =>
          jsonResponse(
            200,
            makeQuiz({
              id: 'quiz-new',
              status: 'failed',
              error: 'El modelo devolvió preguntas inválidas.',
              questions: [],
            }),
          ),
        ),
      }),
    ).then((result) => result.api);

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(1);
    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(2);

    expect(screen.getByRole('alert')).toHaveTextContent('El modelo devolvió preguntas inválidas.');
    expect(screen.queryByText(GENERATING_TEXT)).not.toBeInTheDocument();
    expect(screen.getByText('Falló')).toBeInTheDocument();

    await advance(20_000);
    expect(api.count('GET', QUIZ_PATH)).toBe(2);
  });

  it('stops polling when the page unmounts', async () => {
    // Catches: a leaked timer that keeps hitting the API after the user left the page.
    const { api, view } = await renderAndGenerate(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': createdResponse,
        [`GET ${QUIZ_PATH}`]: pendingResponse,
      }),
    );

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(1);

    view.unmount();
    await advance(20_000);

    expect(api.count('GET', QUIZ_PATH)).toBe(1);
  });

  it('does not schedule another poll when a request finishes after unmount', async () => {
    // Catches: an in-flight response re-arming the timer after cleanup already ran.
    let release!: () => void;
    const gate = new Promise<Response>((resolve) => {
      release = () => resolve(jsonResponse(200, pendingQuiz()));
    });
    const { api, view } = await renderAndGenerate(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': createdResponse,
        [`GET ${QUIZ_PATH}`]: () => gate,
      }),
    );

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(1);

    view.unmount();
    release();
    await settle();
    await advance(20_000);

    expect(api.count('GET', QUIZ_PATH)).toBe(1);
  });

  it('resumes polling a quiz that was already pending when the page loaded', async () => {
    // Catches: a refresh during generation leaving a "pending" quiz that never updates.
    const api = mockFetch(
      lessonRoutes(
        {
          [`GET ${QUIZ_PATH}`]: () =>
            jsonResponse(200, makeQuiz({ id: 'quiz-new', status: 'ready' })),
        },
        [makeQuizSummary({ id: 'quiz-new', status: 'pending', question_count: 0, model: '' })],
      ),
    );
    useFakePollingTimers();
    await act(async () => {
      renderApp('/lecciones/lesson-1');
    });
    await settle();

    expect(screen.getByText(GENERATING_TEXT)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generar cuestionario' })).toBeDisabled();

    await advance(2000);

    expect(api.count('GET', QUIZ_PATH)).toBe(1);
    expect(screen.queryByText(GENERATING_TEXT)).not.toBeInTheDocument();
    expect(screen.getByText('Listo')).toBeInTheDocument();
  });

  it('gives up after repeated polling failures instead of retrying forever', async () => {
    // Catches: an unreachable server leaving a spinner and an endless request loop.
    const api = await renderAndGenerate(
      lessonRoutes({
        'POST /api/v1/lessons/lesson-1/quizzes': createdResponse,
        [`GET ${QUIZ_PATH}`]: () => errorResponse(500, 'internal', 'Error interno del servidor.'),
      }),
    ).then((result) => result.api);

    await advance(2000);
    await advance(2000);
    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);

    expect(screen.getByRole('alert')).toHaveTextContent('Error interno del servidor.');
    expect(screen.queryByText(GENERATING_TEXT)).not.toBeInTheDocument();
    await advance(20_000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);
  });
});
