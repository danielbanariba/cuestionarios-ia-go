import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useParams } from 'react-router';
import {
  getQuiz,
  submitAttempt,
  type Attempt,
  type Quiz,
  type QuizQuestion,
} from '../api';
import { BackLink, ErrorPanel, GeneratingPanel, Loading } from '../components/Feedback';
import { useQuizPolling } from '../useQuizPolling';
import { useResource } from '../useResource';

export function QuizPage() {
  const { id = '' } = useParams();
  return <QuizLoader key={id} id={id} />;
}

function QuizLoader({ id }: { id: string }) {
  const resource = useResource((signal) => getQuiz(id, signal), [id]);

  if (resource.status === 'loading') return <Loading />;
  if (resource.status === 'error') {
    return (
      <>
        <BackLink to="/">Todas las lecciones</BackLink>
        <ErrorPanel error={resource.error} />
      </>
    );
  }
  return <QuizView initialQuiz={resource.data} />;
}

function QuizView({ initialQuiz }: { initialQuiz: Quiz }) {
  const [quiz, setQuiz] = useState(initialQuiz);
  const [pollError, setPollError] = useState<string | null>(null);

  useQuizPolling(
    quiz.status === 'pending' && pollError === null ? quiz.id : null,
    setQuiz,
    (error) => setPollError(error.message),
  );

  return (
    <>
      <BackLink to={`/lecciones/${quiz.lesson_id}`}>Volver a la lección</BackLink>
      <h1>Cuestionario</h1>
      {quiz.status === 'pending' && pollError === null && <GeneratingPanel />}
      {pollError !== null && <ErrorPanel error={new Error(pollError)} />}
      {quiz.status === 'failed' && (
        <ErrorPanel error={new Error(quiz.error ?? 'No se pudo generar el cuestionario.')} />
      )}
      {quiz.status === 'ready' && <QuizTaker quiz={quiz} />}
    </>
  );
}

function optionText(question: QuizQuestion | undefined, index: number): string {
  return question?.options[index] ?? `Opción ${index + 1}`;
}

function QuizTaker({ quiz }: { quiz: Quiz }) {
  const questions = [...quiz.questions].sort((a, b) => a.position - b.position);
  const [answers, setAnswers] = useState<Record<string, number>>({});
  const [attempt, setAttempt] = useState<Attempt | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const answered = questions.filter((question) => answers[question.id] !== undefined).length;
  const allAnswered = questions.length > 0 && answered === questions.length;

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!allAnswered || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      const result = await submitAttempt(
        quiz.id,
        questions.map((question) => ({
          question_id: question.id,
          selected_index: answers[question.id] as number,
        })),
      );
      setAttempt(result);
    } catch (failure) {
      setError(failure);
    } finally {
      setSubmitting(false);
    }
  }

  if (attempt !== null) {
    return (
      <Results
        questions={questions}
        attempt={attempt}
        onRetry={() => {
          setAttempt(null);
          setAnswers({});
        }}
      />
    );
  }

  const missing = questions.length - answered;

  return (
    <form onSubmit={handleSubmit} className="stack" aria-label="Preguntas del cuestionario">
      {questions.map((question, position) => (
        <fieldset key={question.id} className="question" disabled={submitting}>
          <legend>
            <span className="question-number">Pregunta {position + 1}.</span> {question.prompt}
          </legend>
          {question.options.map((option, index) => (
            <label key={index} className="option">
              <input
                type="radio"
                name={`question-${question.id}`}
                value={index}
                checked={answers[question.id] === index}
                onChange={() => setAnswers((current) => ({ ...current, [question.id]: index }))}
              />
              <span>{option}</span>
            </label>
          ))}
        </fieldset>
      ))}

      {error !== null && <ErrorPanel error={error} />}

      <div className="submit-row">
        <button type="submit" className="button" disabled={!allAnswered || submitting}>
          {submitting ? 'Enviando…' : 'Enviar respuestas'}
        </button>
        <p className="hint" aria-live="polite">
          {missing > 0
            ? `Responde todas las preguntas para enviar (faltan ${missing}).`
            : 'Todas las preguntas tienen respuesta.'}
        </p>
      </div>
    </form>
  );
}

function Results({
  questions,
  attempt,
  onRetry,
}: {
  questions: QuizQuestion[];
  attempt: Attempt;
  onRetry: () => void;
}) {
  const byId = new Map(questions.map((question) => [question.id, question]));
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  return (
    <section aria-labelledby="results-title" className="stack">
      <h2 id="results-title" ref={headingRef} tabIndex={-1}>
        Resultado
      </h2>
      <p className="score">
        Obtuviste{' '}
        <strong>
          {attempt.score} de {attempt.total}
        </strong>{' '}
        respuestas correctas.
      </p>

      <ol className="results">
        {attempt.results.map((result) => {
          const question = byId.get(result.question_id);
          return (
            <li
              key={result.question_id}
              className={`result ${result.is_correct ? 'result-correct' : 'result-incorrect'}`}
            >
              <p className="result-status">
                <span className={`badge ${result.is_correct ? 'badge-ready' : 'badge-failed'}`}>
                  {result.is_correct ? 'Correcta' : 'Incorrecta'}
                </span>
              </p>
              <p className="result-prompt">{result.prompt}</p>
              {!result.is_correct && (
                <p>
                  Tu respuesta: <strong>{optionText(question, result.selected_index)}</strong>
                </p>
              )}
              <p>
                Respuesta correcta: <strong>{optionText(question, result.correct_index)}</strong>
              </p>
              <p className="explanation">
                <strong>Explicación:</strong> {result.explanation}
              </p>
            </li>
          );
        })}
      </ol>

      <div className="submit-row">
        <button type="button" className="button button-secondary" onClick={onRetry}>
          Intentar de nuevo
        </button>
      </div>
    </section>
  );
}
