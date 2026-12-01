function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function parseImportObject(content: string): Record<string, unknown> | undefined {
  try {
    const parsed: unknown = JSON.parse(content);
    return isRecord(parsed) ? parsed : undefined;
  } catch {
    return undefined;
  }
}

export function incomingRecordCounts(value: unknown, kinds: readonly string[]): Record<string, number> {
  if (!isRecord(value) || !Array.isArray(value.records)) return Object.fromEntries(kinds.map((kind) => [kind, 0]));
  const recordKinds = value.records.flatMap((record) => isRecord(record) && typeof record.kind === "string" ? [record.kind] : []);
  return Object.fromEntries(kinds.map((kind) => [kind, recordKinds.filter((recordKind) => recordKind === kind).length]));
}
