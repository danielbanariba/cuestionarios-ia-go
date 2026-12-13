import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { errorMessage } from '../api';

export function Loading({ label = 'Cargando…' }: { label?: string }) {
  return (
    <p role="status" className="muted">
      {label}
    </p>
  );
}

export function ErrorPanel({ error, children }: { error: unknown; children?: ReactNode }) {
  return (
    <div role="alert" className="alert alert-error">
      <p>{errorMessage(error)}</p>
      {children}
    </div>
  );
}

export function BackLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <p>
      <Link to={to} className="back-link">
        ← {children}
      </Link>
    </p>
  );
}

export function GeneratingPanel() {
  return (
    <div role="status" className="alert alert-info generating">
      <span className="spinner" aria-hidden="true" />
      <span>Generando con IA… puede tardar un par de minutos</span>
    </div>
  );
}
