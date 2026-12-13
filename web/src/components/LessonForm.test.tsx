import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { errorResponse, jsonResponse, makeLesson, mockFetch } from '../test/helpers';
import { LessonForm } from './LessonForm';

const VALID_TITLE = 'La fotosíntesis';
const VALID_CONTENT = 'Las plantas convierten la luz del sol en energía química dentro de sus cloroplastos.';

async function fill(user: ReturnType<typeof userEvent.setup>, title: string, content: string) {
  const titleInput = screen.getByLabelText('Título');
  const contentInput = screen.getByLabelText('Contenido');
  await user.clear(titleInput);
  if (title !== '') await user.type(titleInput, title);
  await user.clear(contentInput);
  if (content !== '') {
    await user.click(contentInput);
    await user.paste(content);
  }
}

describe('LessonForm client-side checks', () => {
  it('blocks submit and shows messages under both inputs when they are too short', async () => {
    // Catches: invalid lessons being sent to the API, or errors not tied to their inputs.
    const api = mockFetch({});
    const onCreated = vi.fn();
    const user = userEvent.setup();
    render(<LessonForm onCreated={onCreated} />);

    await fill(user, 'ab', 'texto corto');
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(api.fn).not.toHaveBeenCalled();
    expect(onCreated).not.toHaveBeenCalled();
    expect(screen.getByLabelText('Título')).toHaveAccessibleDescription(
      /El título debe tener al menos 3 caracteres/,
    );
    expect(screen.getByLabelText('Título')).toBeInvalid();
    expect(screen.getByLabelText('Contenido')).toHaveAccessibleDescription(
      /El contenido debe tener al menos 50 caracteres/,
    );
    expect(screen.getByLabelText('Título')).toHaveFocus();
  });

  it('measures length after trimming, so padding does not satisfy the minimum', async () => {
    // Catches: counting raw length, which would let "   ab   " through and get a 422.
    const api = mockFetch({});
    const user = userEvent.setup();
    render(<LessonForm onCreated={vi.fn()} />);

    await fill(user, '   ab   ', VALID_CONTENT);
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(api.fn).not.toHaveBeenCalled();
    expect(screen.getByLabelText('Título')).toHaveAccessibleDescription(/al menos 3 caracteres/);
  });

  it('blocks a title over 120 characters and content over 8000', async () => {
    // Catches: missing upper bounds (the API would reject them anyway).
    const api = mockFetch({});
    const user = userEvent.setup();
    render(<LessonForm onCreated={vi.fn()} />);

    await fill(user, 'a'.repeat(121), 'b'.repeat(8001));
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(api.fn).not.toHaveBeenCalled();
    expect(screen.getByLabelText('Título')).toHaveAccessibleDescription(/no puede superar 120/);
    expect(screen.getByLabelText('Contenido')).toHaveAccessibleDescription(/no puede superar 8000/);
  });

  it('sends trimmed values when valid and reports the created lesson', async () => {
    // Catches: untrimmed payloads, or the parent never learning about the new lesson.
    const created = makeLesson({ id: 'new-lesson' });
    const api = mockFetch({ 'POST /api/v1/lessons': () => jsonResponse(201, created) });
    const onCreated = vi.fn();
    const user = userEvent.setup();
    render(<LessonForm onCreated={onCreated} />);

    await fill(user, `  ${VALID_TITLE}  `, VALID_CONTENT);
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(created));
    expect(api.calls[0]?.body).toEqual({ title: VALID_TITLE, content: VALID_CONTENT });
  });
});

describe('LessonForm server errors', () => {
  it('renders server field errors under the matching inputs and keeps what was typed', async () => {
    // Catches: server messages shown in the wrong place, lost, or the form being cleared.
    mockFetch({
      'POST /api/v1/lessons': () =>
        errorResponse(422, 'validation_error', 'Datos inválidos.', {
          fields: { title: 'Ya existe una lección con ese título.', content: 'Contenido no válido.' },
        }),
    });
    const onCreated = vi.fn();
    const user = userEvent.setup();
    render(<LessonForm onCreated={onCreated} />);

    await fill(user, VALID_TITLE, VALID_CONTENT);
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(await screen.findByText('Ya existe una lección con ese título.')).toBeInTheDocument();
    expect(screen.getByLabelText('Título')).toHaveAccessibleDescription(
      /Ya existe una lección con ese título\./,
    );
    expect(screen.getByLabelText('Contenido')).toHaveAccessibleDescription(
      /Contenido no válido\./,
    );
    expect(screen.getByLabelText('Título')).toHaveValue(VALID_TITLE);
    expect(screen.getByLabelText('Contenido')).toHaveValue(VALID_CONTENT);
    expect(onCreated).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Crear lección' })).toBeEnabled();
  });

  it('shows errors for unknown fields in a form-level alert instead of dropping them', async () => {
    // Catches: a 422 whose field name the form does not know ending as a silent no-op.
    mockFetch({
      'POST /api/v1/lessons': () =>
        errorResponse(422, 'validation_error', 'Datos inválidos.', {
          fields: { body: 'El cuerpo de la solicitud no es válido.' },
        }),
    });
    const user = userEvent.setup();
    render(<LessonForm onCreated={vi.fn()} />);

    await fill(user, VALID_TITLE, VALID_CONTENT);
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'El cuerpo de la solicitud no es válido.',
    );
  });

  it('shows the server message when the failure has no field errors', async () => {
    // Catches: a 500 or network failure leaving the user with no feedback at all.
    mockFetch({
      'POST /api/v1/lessons': () => errorResponse(500, 'internal', 'Error interno del servidor.'),
    });
    const user = userEvent.setup();
    render(<LessonForm onCreated={vi.fn()} />);

    await fill(user, VALID_TITLE, VALID_CONTENT);
    await user.click(screen.getByRole('button', { name: 'Crear lección' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('Error interno del servidor.');
  });

  it('clears a field error as soon as the user edits that field', async () => {
    // Catches: a stale error staying on screen (and aria-invalid set) after the user fixes it.
    mockFetch({});
    const user = userEvent.setup();
    render(<LessonForm onCreated={vi.fn()} />);

    await user.click(screen.getByRole('button', { name: 'Crear lección' }));
    expect(screen.getByLabelText('Título')).toBeInvalid();

    await user.type(screen.getByLabelText('Título'), 'Ok');

    expect(screen.getByLabelText('Título')).toBeValid();
    expect(screen.getByLabelText('Contenido')).toBeInvalid();
  });
});
