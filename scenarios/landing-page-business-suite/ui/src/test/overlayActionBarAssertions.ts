import { screen } from '@testing-library/react';
import { expect } from 'vitest';

export function expectActionBarOrder(primaryId: string, secondaryId: string): void {
  const bar = screen.getByRole('group', { name: 'Actions' });
  const buttons = Array.from(bar.querySelectorAll<HTMLButtonElement>('button[data-action-id]'));
  // OverlayActionBar receives the primary action first, then reverses the
  // visual row so that the primary action sits at the right edge. The DOM
  // order therefore remains secondary then primary for visual/tab order.
  expect(buttons.map((button) => button.dataset.actionId)).toEqual([secondaryId, primaryId]);
  expect(buttons.map((button) => button.dataset.primary)).toEqual(['false', 'true']);
}
