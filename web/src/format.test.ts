import { describe, expect, it } from 'vitest';
import { rateLimitMessage } from './format';

describe('rateLimitMessage', () => {
  it.each([
    [1800, 'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 30 minutos.'],
    [60, 'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 1 minuto.'],
    [61, 'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 2 minutos.'],
    [1, 'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 1 minuto.'],
    [0, 'Alcanzaste el límite de generaciones por hora. Intenta de nuevo en 1 minuto.'],
  ])('rounds %i seconds up to whole minutes without ever saying 0', (seconds, expected) => {
    // Catches: floor() telling the user "0 minutos" or a wrong plural for 1.
    expect(rateLimitMessage(seconds)).toBe(expected);
  });

  it('falls back to a generic wait when Retry-After is unknown', () => {
    // Catches: "undefined minutos" or "NaN minutos" in the UI.
    expect(rateLimitMessage(undefined)).toBe(
      'Alcanzaste el límite de generaciones por hora. Intenta de nuevo más tarde.',
    );
  });
});
