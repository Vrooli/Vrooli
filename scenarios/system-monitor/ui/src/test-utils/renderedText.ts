import { expect } from 'vitest';

/** Words that mean a value never reached the screen. */
const MISSING_VALUE_WORDS = /\b(undefined|NaN|null)\b/;
const READ_ATTRIBUTES = ['aria-label', 'title', 'alt', 'placeholder'];

/**
 * Fails when rendered text, or an attribute a person or screen reader reads,
 * shows "undefined", "NaN" or "null". A value missing upstream should read as
 * a sentence about its absence, never as a programming word.
 */
export function expectNoMissingValueText(container: Element): void {
  expect(container.textContent ?? '').not.toMatch(MISSING_VALUE_WORDS);
  for (const element of container.querySelectorAll('*')) {
    for (const attribute of READ_ATTRIBUTES) {
      const value = element.getAttribute(attribute);
      if (value !== null) expect(value, `${element.tagName.toLowerCase()}[${attribute}]`).not.toMatch(MISSING_VALUE_WORDS);
    }
  }
}
