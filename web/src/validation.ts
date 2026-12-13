import type { FieldErrors } from './api';

// Limits mirror the API (SPEC.md, Domain).
export const TITLE_MIN = 3;
export const TITLE_MAX = 120;
export const CONTENT_MIN = 50;
export const CONTENT_MAX = 8000;
export const QUESTIONS_MIN = 3;
export const QUESTIONS_MAX = 10;
export const QUESTIONS_DEFAULT = 5;

/** Length in characters (code points) after trimming, like the API counts it. */
export function trimmedLength(value: string): number {
  return Array.from(value.trim()).length;
}

export function validateLesson(input: { title: string; content: string }): FieldErrors {
  const errors: FieldErrors = {};

  const titleLength = trimmedLength(input.title);
  if (titleLength < TITLE_MIN) {
    errors.title = `El título debe tener al menos ${TITLE_MIN} caracteres.`;
  } else if (titleLength > TITLE_MAX) {
    errors.title = `El título no puede superar ${TITLE_MAX} caracteres.`;
  }

  const contentLength = trimmedLength(input.content);
  if (contentLength < CONTENT_MIN) {
    errors.content = `El contenido debe tener al menos ${CONTENT_MIN} caracteres.`;
  } else if (contentLength > CONTENT_MAX) {
    errors.content = `El contenido no puede superar ${CONTENT_MAX} caracteres.`;
  }

  return errors;
}
