import { useEffect, useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { listLessons, type LessonSummary } from '../api';
import { ErrorPanel, Loading } from '../components/Feedback';
import { LessonForm } from '../components/LessonForm';
import { formatDate, quizCountLabel } from '../format';

const PAGE_SIZE = 20;

export function LessonsPage() {
  const navigate = useNavigate();
  const [lessons, setLessons] = useState<LessonSummary[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    const controller = new AbortController();
    listLessons({ limit: PAGE_SIZE, offset: 0 }, controller.signal).then(
      (page) => {
        if (controller.signal.aborted) return;
        setLessons(page.items);
        setTotal(page.total);
        setLoading(false);
      },
      (failure: unknown) => {
        if (controller.signal.aborted) return;
        setError(failure);
        setLoading(false);
      },
    );
    return () => controller.abort();
  }, []);

  async function loadMore() {
    setLoadingMore(true);
    setError(null);
    try {
      const page = await listLessons({ limit: PAGE_SIZE, offset: lessons.length });
      setLessons((current) => [...current, ...page.items]);
      setTotal(page.total);
    } catch (failure) {
      setError(failure);
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <>
      <h1>Lecciones</h1>

      <section aria-labelledby="lessons-title" className="stack">
        <h2 id="lessons-title" className="visually-hidden">
          Lista de lecciones
        </h2>
        {loading && <Loading />}
        {error !== null && <ErrorPanel error={error} />}
        {!loading && lessons.length === 0 && error === null && (
          <p className="muted">Aún no hay lecciones. Crea la primera con el formulario de abajo.</p>
        )}
        {lessons.length > 0 && (
          <ul className="card-list">
            {lessons.map((lesson) => (
              <li key={lesson.id} className="card">
                <Link to={`/lecciones/${lesson.id}`} className="card-title">
                  {lesson.title}
                </Link>
                <p className="meta">
                  {formatDate(lesson.created_at)} · {quizCountLabel(lesson.quiz_count)}
                </p>
              </li>
            ))}
          </ul>
        )}
        {lessons.length < total && (
          <div>
            <button
              type="button"
              className="button button-secondary"
              onClick={loadMore}
              disabled={loadingMore}
            >
              {loadingMore ? 'Cargando…' : 'Mostrar más'}
            </button>
          </div>
        )}
      </section>

      <section aria-labelledby="new-lesson-title" className="stack section-gap">
        <h2 id="new-lesson-title">Nueva lección</h2>
        <LessonForm onCreated={(lesson) => navigate(`/lecciones/${lesson.id}`)} />
      </section>
    </>
  );
}
