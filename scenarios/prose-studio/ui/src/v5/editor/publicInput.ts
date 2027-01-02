export function publicInput(input: string) {
  const text = input.trim();
  return /^https?:\/\//i.test(text)
    ? { urls: text.split(/\s+/) }
    : { query: text };
}
