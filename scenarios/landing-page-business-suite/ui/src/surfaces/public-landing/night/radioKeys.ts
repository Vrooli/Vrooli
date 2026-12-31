import type { KeyboardEvent } from 'react';

/** Arrow keys move through a radio group, as they do in a native one. */
export function radioKeys(event: KeyboardEvent<HTMLElement>) {
  const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  const list = [...event.currentTarget.querySelectorAll<HTMLElement>('[role=radio]')];
  const next = list[(list.indexOf(document.activeElement as HTMLElement) + step + list.length) % list.length];
  next?.click(); next?.focus();
}
