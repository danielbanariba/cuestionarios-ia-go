import { useState } from 'react';
import { Link, useParams } from 'react-router';
import {
  ApiError,
  createQuiz,
  errorMessage,
  getLesson,
  listQuizzes,
  type Lesson,
  type Quiz,
  type QuizSummary,
} from '../api';
import { BackLink, ErrorPanel, GeneratingPanel, Loading } from '../components/Feedback';
import { formatDate, questionCountLabel, rateLimitMessage, statusLabel } from '../format';
import { useQuizPolling } from '../useQuizPolling';
import { useResource } from '../useResource';
import { QUESTIONS_DEFAULT, QUESTIONS_MAX, QUESTIONS_MIN } from '../validation';

const QUESTION_OPTIONS = Array.from(
  { length: QUESTIONS_MAX - QUESTIONS_MIN + 1 },
  (_, index) => QUESTIONS_MIN + index,
);

export function LessonPage() {
  const { id = '' } = useParams();
  // The key resets all state when the route changes from one lesson to another.
  return <LessonLoader key={id} id={id} />;
}

function LessonLoader({ id }: { id: string }) {
  const resource = useResource(async (signal) => {
    const [lesson, quizzes] = await Promise.all([getLesson(id, signal), listQuizzes(id, signal)]);
    return { lesson, quizzes: quizzes.items };
  }, [id]);

  if (resource.status === 'loading') return <Loading />;
  if (resource.status === 'error') {
    return (
      <ErrorPanel error={resource.error}>
        <p>
          <Link to="/">Volver a las lecciones</Link>
        </p>
      </ErrorPanel>
    );
  }
  return <LessonDetail lesson={resource.data.lesson} initialQuizzes={resource.data.quizzes} />;
}

function generationErrorMessage(error: unknown): string {
  if (error instanceof ApiError && (error.status === 429 || error.code === 'rate_limited')) {
    return rateLimitMessage(error.retryAfterSeconds);
  }
  return errorMessage(error);
}

function LessonDetail({
  lesson,
  initialQuizzes,
}: {
  lesson: Lesson;
  initialQuizzes: QuizSummary[];
}) {
  const [quizzes, setQuizzes] = useState(initialQuizzes);
  const [numQuestions, setNumQuestions] = useState(QUESTIONS_DEFAULT);
  const [starting, setStarting] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [pollFailed, setPollFailed] = useState(false);

  // A pending quiz found on load (for example after a refresh) is tracked the same way as a new one.
  const pendingId = quizzes.find((quiz) => quiz.status === 'pending')?.id ?? null;
  const generating = pendingId !== null && !pollFailed;

  useQuizPolling(
    generating ? pendingId : null,
    (quiz: Quiz) => {
      if (quiz.status === 'pending') return;
      setQuizzes((current) =>
        current.map((item) =>
          item.id === quiz.id
            ? { ...item, status: quiz.status, model: quiz.model, question_count: quiz.questions.length }
            : item,
        ),
      );
      if (quiz.status === 'failed') {
        setMessage(quiz.error ?? 'No se pudo generar el cuestionario. Intenta de nuevo.');
      }
    },
    (error) => {
      setPollFailed(true);
      setMessage(error.message);
    },
  );

  async function handleGenerate() {
    setStarting(true);
    setMessage(null);
    setPollFailed(false);
    try {
      const quiz = await createQuiz(lesson.id, numQuestions);
      const summary: QuizSummary = {
        id: quiz.id,
        status: quiz.status,
        model: quiz.model,
        question_count: quiz.questions.length,
        created_at: quiz.created_at,
      };
      setQuizzes((current) => [summary, ...current]);
    } catch (error) {
      setMessage(generationErrorMessage(error));
    } finally {
      setStarting(false);
    }
  }

  return (
    <>
      <BackLink to="/">Todas las lecciones</BackLink>
      <h1>{lesson.title}</h1>
      <p className="meta">Creada el {formatDate(lesson.created_at)}</p>
      <div className="lesson-content">{lesson.content}</div>

      <section aria-labelledby="generate-title" className="stack section-gap">
        <h2 id="generate-title">Generar cuestionario</h2>
        <div className="inline-form">
          <div className="field">
            <label htmlFor="num-questions">Número de preguntas</label>
            <select
              id="num-questions"
              value={numQuestions}
              onChange={(event) => setNumQuestions(Number(event.target.value))}
              disabled={starting || generating}
            >
              {QUESTION_OPTIONS.map((count) => (
                <option key={count} value={count}>
                  {count}
                </option>
              ))}
            </select>
          </div>
          <button
            type="button"
            className="button"
            onClick={handleGenerate}
            disabled={starting || generating}
          >
            Generar cuestionario
          </button>
        </div>
        {generating && <GeneratingPanel />}
        {message !== null && (
          <div role="alert" className="alert alert-error">
            {message}
          </div>
        )}
      </section>

      <section aria-labelledby="quizzes-title" className="stack section-gap">
        <h2 id="quizzes-title">Cuestionarios</h2>
        {quizzes.length === 0 ? (
          <p className="muted">Esta lección todavía no tiene cuestionarios.</p>
        ) : (
          <ul className="card-list">
            {quizzes.map((quiz) => (
              <li key={quiz.id} className="card">
                <Link to={`/cuestionarios/${quiz.id}`} className="card-title">
                  Cuestionario del {formatDate(quiz.created_at)}
                </Link>
                <p className="meta">
                  <span className={`badge badge-${quiz.status}`}>{statusLabel(quiz.status)}</span>
                  {quiz.status === 'ready' && ` ${questionCountLabel(quiz.question_count)}`}
                  {quiz.model !== '' && ` · ${quiz.model}`}
                </p>
              </li>
            ))}
          </ul>
        )}
      </section>
    </>
  );
}
