export function requireValue<T>(value: T | null | undefined, description: string): T {
  if (value === null || value === undefined) throw new Error(`Expected ${description} to be present.`);
  return value;
}

export function requireArrayItem<T>(values: readonly T[], index: number, description: string): T {
  const value = values.at(index);
  if (value === undefined) throw new Error(`Expected ${description} at index ${index}.`);
  return value;
}

export function requireHTMLElement(value: Element | null, description: string): HTMLElement {
  if (!(value instanceof HTMLElement)) throw new Error(`Expected ${description} to be an HTML element.`);
  return value;
}

export function requireInstanceOf<T>(
  value: unknown,
  guard: (value: unknown) => value is T,
  description: string,
): T {
  if (!guard(value)) throw new Error(`Expected ${description} to have the expected type.`);
  return value;
}
