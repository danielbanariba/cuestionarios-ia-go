import { useRef, useState, type FormEvent } from 'react';
import { ApiError, createLesson, errorMessage, type FieldErrors, type Lesson } from '../api';
import {
  CONTENT_MAX,
  CONTENT_MIN,
  TITLE_MAX,
  TITLE_MIN,
  trimmedLength,
  validateLesson,
} from '../validation';

interface Props {
  onCreated: (lesson: Lesson) => void;
}

export function LessonForm({ onCreated }: Props) {
  const [title, setTitle] = useState('');
  const [content, setContent] = useState('');
  const [errors, setErrors] = useState<FieldErrors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const titleRef = useRef<HTMLInputElement>(null);
  const contentRef = useRef<HTMLTextAreaElement>(null);

  function focusFirstInvalid(fieldErrors: FieldErrors) {
    if (fieldErrors.title) titleRef.current?.focus();
    else if (fieldErrors.content) contentRef.current?.focus();
  }

  function clearError(field: 'title' | 'content') {
    setErrors((current) => {
      if (!(field in current)) return current;
      const { [field]: _removed, ...rest } = current;
      return rest;
    });
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting) return;

    const clientErrors = validateLesson({ title, content });
    if (Object.keys(clientErrors).length > 0) {
      setErrors(clientErrors);
      setFormError(null);
      focusFirstInvalid(clientErrors);
      return;
    }

    setErrors({});
    setFormError(null);
    setSubmitting(true);
    try {
      const lesson = await createLesson({ title: title.trim(), content: content.trim() });
      onCreated(lesson);
    } catch (error) {
      if (error instanceof ApiError && error.fields) {
        // Errors for fields this form does not have still need to be visible somewhere.
        const known: FieldErrors = {};
        const others: string[] = [];
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'title' || field === 'content') known[field] = message;
          else others.push(message);
        }
        setErrors(known);
        if (others.length > 0) setFormError(others.join(' '));
        else if (Object.keys(known).length === 0) setFormError(error.message);
        focusFirstInvalid(known);
      } else {
        setFormError(errorMessage(error));
      }
    } finally {
      setSubmitting(false);
    }
  }

  const contentLength = trimmedLength(content);

  return (
    <form onSubmit={handleSubmit} noValidate aria-label="Nueva lección" className="stack">
      {formError && (
        <div role="alert" className="alert alert-error">
          {formError}
        </div>
      )}

      <div className="field">
        <label htmlFor="lesson-title">Título</label>
        <input
          id="lesson-title"
          ref={titleRef}
          type="text"
          autoComplete="off"
          value={title}
          onChange={(event) => {
            setTitle(event.target.value);
            clearError('title');
          }}
          aria-invalid={errors.title ? true : undefined}
          aria-describedby={errors.title ? 'lesson-title-hint lesson-title-error' : 'lesson-title-hint'}
        />
        <p id="lesson-title-hint" className="hint">
          Entre {TITLE_MIN} y {TITLE_MAX} caracteres.
        </p>
        {errors.title && (
          <p id="lesson-title-error" className="field-error">
            {errors.title}
          </p>
        )}
      </div>

      <div className="field">
        <label htmlFor="lesson-content">Contenido</label>
        <textarea
          id="lesson-content"
          ref={contentRef}
          rows={10}
          value={content}
          onChange={(event) => {
            setContent(event.target.value);
            clearError('content');
          }}
          aria-invalid={errors.content ? true : undefined}
          aria-describedby={
            errors.content ? 'lesson-content-hint lesson-content-error' : 'lesson-content-hint'
          }
        />
        <p id="lesson-content-hint" className="hint">
          Entre {CONTENT_MIN} y {CONTENT_MAX} caracteres. Llevas {contentLength}.
        </p>
        {errors.content && (
          <p id="lesson-content-error" className="field-error">
            {errors.content}
          </p>
        )}
      </div>

      <div>
        <button type="submit" className="button" disabled={submitting}>
          {submitting ? 'Guardando…' : 'Crear lección'}
        </button>
      </div>
    </form>
  );
}
