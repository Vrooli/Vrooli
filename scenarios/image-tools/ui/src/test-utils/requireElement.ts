export function requireElement<T extends Element>(
  value: Element | null,
  constructor: { new (): T },
): T {
  if (value instanceof constructor) return value;
  throw new Error(`Expected ${constructor.name} element.`);
}
