import { act, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { Attempt } from '../api';
import {
  advance,
  errorResponse,
  jsonResponse,
  makeQuiz,
  mockFetch,
  renderApp,
  sequence,
  settle,
  useFakePollingTimers,
} from '../test/helpers';

const QUIZ_PATH = '/api/v1/quizzes/quiz-1';

const attempt: Attempt = {
  id: 'attempt-1',
  quiz_id: 'quiz-1',
  score: 2,
  total: 3,
  created_at: '2026-12-03T10:00:00Z',
  results: [
    {
      question_id: 'q1',
      prompt: '¿Dónde ocurre la fotosíntesis?',
      selected_index: 0,
      correct_index: 0,
      is_correct: true,
      explanation: 'El texto dice que ocurre en los cloroplastos.',
    },
    {
      question_id: 'q2',
      prompt: '¿Qué fuente de energía usan las plantas?',
      selected_index: 1,
      correct_index: 0,
      is_correct: false,
      explanation: 'La lección indica que las plantas usan la luz del sol.',
    },
    {
      question_id: 'q3',
      prompt: '¿Qué tipo de energía se produce?',
      selected_index: 1,
      correct_index: 1,
      is_correct: true,
      explanation: 'Se produce energía química.',
    },
  ],
};

async function answer(user: ReturnType<typeof userEvent.setup>, options: string[]) {
  for (const option of options) {
    await user.click(await screen.findByRole('radio', { name: option }));
  }
}

describe('taking a quiz', () => {
  it('keeps submit disabled until every question has an answer', async () => {
    // Catches: partial attempts being sent (the API would answer 422).
    mockFetch({ [`GET ${QUIZ_PATH}`]: () => jsonResponse(200, makeQuiz()) });
    const user = userEvent.setup();
    renderApp('/cuestionarios/quiz-1');

    const submit = await screen.findByRole('button', { name: 'Enviar respuestas' });
    expect(submit).toBeDisabled();
    expect(screen.getAllByRole('group')).toHaveLength(3);

    await answer(user, ['Cloroplastos']);
    expect(submit).toBeDisabled();
    await answer(user, ['Luz del sol']);
    expect(submit).toBeDisabled();
    expect(screen.getByText(/faltan 1/)).toBeInTheDocument();

    await answer(user, ['Química']);
    expect(submit).toBeEnabled();
  });

  it('keeps one independent radio group per question', async () => {
    // Catches: questions sharing a radio name, where answering one clears the previous one.
    mockFetch({ [`GET ${QUIZ_PATH}`]: () => jsonResponse(200, makeQuiz()) });
    const user = userEvent.setup();
    renderApp('/cuestionarios/quiz-1');

    await answer(user, ['Cloroplastos', 'Luz del sol']);

    expect(screen.getByRole('radio', { name: 'Cloroplastos' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Luz del sol' })).toBeChecked();
    await answer(user, ['Mitocondrias']);
    expect(screen.getByRole('radio', { name: 'Cloroplastos' })).not.toBeChecked();
    expect(screen.getByRole('radio', { name: 'Luz del sol' })).toBeChecked();
  });

  it('submits the selected index per question id and shows score, marks, correct option and explanation', async () => {
    // Catches: wrong answer payload, and a results view that hides what was wrong and why.
    const api = mockFetch({
      [`GET ${QUIZ_PATH}`]: () => jsonResponse(200, makeQuiz()),
      [`POST ${QUIZ_PATH}/attempts`]: () => jsonResponse(201, attempt),
    });
    const user = userEvent.setup();
    renderApp('/cuestionarios/quiz-1');

    await answer(user, ['Cloroplastos', 'Calor del suelo', 'Química']);
    await user.click(screen.getByRole('button', { name: 'Enviar respuestas' }));

    expect(await screen.findByText(/2 de 3/)).toBeInTheDocument();
    const post = api.calls.find((call) => call.method === 'POST');
    expect(post?.body).toEqual({
      answers: [
        { question_id: 'q1', selected_index: 0 },
        { question_id: 'q2', selected_index: 1 },
        { question_id: 'q3', selected_index: 1 },
      ],
    });

    const [first, second, third] = screen.getAllByRole('listitem');
    expect(within(first!).getByText('Correcta')).toBeInTheDocument();
    expect(within(first!).queryByText(/Tu respuesta/)).not.toBeInTheDocument();
    expect(within(first!).getByText(/cloroplastos\./)).toBeInTheDocument();

    expect(within(second!).getByText('Incorrecta')).toBeInTheDocument();
    expect(within(second!).getByText('¿Qué fuente de energía usan las plantas?')).toBeInTheDocument();
    expect(within(second!).getByText(/Tu respuesta:/)).toHaveTextContent('Calor del suelo');
    expect(within(second!).getByText(/Respuesta correcta:/)).toHaveTextContent('Luz del sol');
    expect(within(second!).getByText(/usan la luz del sol/)).toBeInTheDocument();

    expect(within(third!).getByText('Correcta')).toBeInTheDocument();
    expect(screen.getAllByText('Incorrecta')).toHaveLength(1);
    expect(screen.queryByRole('button', { name: 'Enviar respuestas' })).not.toBeInTheDocument();
  });

  it('lets the user try again with a clean form', async () => {
    // Catches: stale answers surviving a retry, which would let a blind resubmit through.
    mockFetch({
      [`GET ${QUIZ_PATH}`]: () => jsonResponse(200, makeQuiz()),
      [`POST ${QUIZ_PATH}/attempts`]: () => jsonResponse(201, attempt),
    });
    const user = userEvent.setup();
    renderApp('/cuestionarios/quiz-1');
    await answer(user, ['Cloroplastos', 'Calor del suelo', 'Química']);
    await user.click(screen.getByRole('button', { name: 'Enviar respuestas' }));

    await user.click(await screen.findByRole('button', { name: 'Intentar de nuevo' }));

    expect(screen.getByRole('button', { name: 'Enviar respuestas' })).toBeDisabled();
    expect(screen.getByRole('radio', { name: 'Cloroplastos' })).not.toBeChecked();
  });

  it('shows the API message on a 409 and keeps the answers so the user can retry', async () => {
    // Catches: a failed submit losing the user's answers or failing silently.
    mockFetch({
      [`GET ${QUIZ_PATH}`]: () => jsonResponse(200, makeQuiz()),
      [`POST ${QUIZ_PATH}/attempts`]: () =>
        errorResponse(409, 'conflict', 'El cuestionario todavía no está listo.'),
    });
    const user = userEvent.setup();
    renderApp('/cuestionarios/quiz-1');
    await answer(user, ['Cloroplastos', 'Luz del sol', 'Química']);

    await user.click(screen.getByRole('button', { name: 'Enviar respuestas' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'El cuestionario todavía no está listo.',
    );
    expect(screen.getByRole('radio', { name: 'Cloroplastos' })).toBeChecked();
    expect(screen.getByRole('button', { name: 'Enviar respuestas' })).toBeEnabled();
  });

  it('shows why a failed quiz failed and offers no questions', async () => {
    // Catches: a failed quiz rendering an empty, submittable form.
    mockFetch({
      [`GET ${QUIZ_PATH}`]: () =>
        jsonResponse(
          200,
          makeQuiz({ status: 'failed', error: 'La generación se interrumpió.', questions: [] }),
        ),
    });

    renderApp('/cuestionarios/quiz-1');

    expect(await screen.findByRole('alert')).toHaveTextContent('La generación se interrumpió.');
    expect(screen.queryByRole('button', { name: 'Enviar respuestas' })).not.toBeInTheDocument();
  });

  it('polls a pending quiz and shows the questions once it is ready', async () => {
    // Catches: opening a quiz still being generated and being stuck without ever updating.
    const api = mockFetch({
      [`GET ${QUIZ_PATH}`]: sequence(
        () => jsonResponse(200, makeQuiz({ status: 'pending', questions: [] })),
        () => jsonResponse(200, makeQuiz({ status: 'pending', questions: [] })),
        () => jsonResponse(200, makeQuiz()),
      ),
    });
    useFakePollingTimers();
    await act(async () => {
      renderApp('/cuestionarios/quiz-1');
    });
    await settle();

    expect(screen.getByText('Generando con IA… puede tardar un par de minutos')).toBeInTheDocument();
    expect(api.count('GET', QUIZ_PATH)).toBe(1);

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(2);
    expect(screen.queryByRole('button', { name: 'Enviar respuestas' })).not.toBeInTheDocument();

    await advance(2000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);
    expect(screen.getByRole('button', { name: 'Enviar respuestas' })).toBeDisabled();
    expect(screen.queryByText(/Generando con IA/)).not.toBeInTheDocument();

    await advance(20_000);
    expect(api.count('GET', QUIZ_PATH)).toBe(3);
  });
});
