import type { QuizStatus } from './api';

/** Message for a 429; N comes from the Retry-After header, rounded up to whole minutes. */
export function rateLimitMessage(retryAfterSeconds?: number): string {
  const base = 'Alcanzaste el límite de generaciones por hora.';
  if (retryAfterSeconds === undefined) return `${base} Intenta de nuevo más tarde.`;
  const minutes = Math.max(1, Math.ceil(retryAfterSeconds / 60));
  return `${base} Intenta de nuevo en ${minutes} ${minutes === 1 ? 'minuto' : 'minutos'}.`;
}

export function formatDate(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleDateString('es', { day: 'numeric', month: 'short', year: 'numeric' });
}

export function quizCountLabel(count: number): string {
  if (count === 0) return 'Sin cuestionarios';
  return count === 1 ? '1 cuestionario' : `${count} cuestionarios`;
}

export function questionCountLabel(count: number): string {
  return count === 1 ? '1 pregunta' : `${count} preguntas`;
}

export function statusLabel(status: QuizStatus): string {
  switch (status) {
    case 'pending':
      return 'Generando…';
    case 'ready':
      return 'Listo';
    case 'failed':
      return 'Falló';
  }
}
