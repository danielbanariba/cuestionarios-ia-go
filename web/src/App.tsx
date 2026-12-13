import { Link, Route, Routes } from 'react-router';
import { LessonPage } from './pages/LessonPage';
import { LessonsPage } from './pages/LessonsPage';
import { QuizPage } from './pages/QuizPage';

function NotFound() {
  return (
    <>
      <h1>Página no encontrada</h1>
      <p>
        <Link to="/">Volver a las lecciones</Link>
      </p>
    </>
  );
}

export function App() {
  return (
    <div className="app">
      <a className="skip-link" href="#main">
        Saltar al contenido
      </a>
      <header className="app-header">
        <Link to="/" className="brand">
          Cuestionarios IA
        </Link>
      </header>
      <main id="main" className="app-main">
        <Routes>
          <Route path="/" element={<LessonsPage />} />
          <Route path="/lecciones/:id" element={<LessonPage />} />
          <Route path="/cuestionarios/:id" element={<QuizPage />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </main>
    </div>
  );
}
