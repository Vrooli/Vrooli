export function crews<T extends { id: string }>(agents: T[]) {
  if (agents.length <= 12) return [agents];
  const size = Math.max(8, Math.ceil(agents.length / 12));
  const stable = [...agents].sort((a, b) => a.id.localeCompare(b.id));
  return Array.from({ length: Math.ceil(stable.length / size) }, (_, i) =>
    stable.slice(i * size, (i + 1) * size),
  );
}
