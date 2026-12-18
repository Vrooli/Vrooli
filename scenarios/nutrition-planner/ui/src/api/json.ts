import type { JsonValue } from "@bufbuild/protobuf";

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isJsonValue(value: unknown): value is JsonValue {
  if (value === null || typeof value === "string" || typeof value === "boolean") return true;
  if (typeof value === "number") return Number.isFinite(value);
  if (Array.isArray(value)) return value.every(isJsonValue);
  return isRecord(value) && Object.values(value).every(isJsonValue);
}

export function parseJson<T>(json: string, isValue: (value: unknown) => value is T): T {
  const value: unknown = JSON.parse(json);
  if (!isValue(value)) throw new Error("The API returned an invalid JSON value.");
  return value;
}

export function jsonValue(value: unknown): JsonValue {
  if (!isJsonValue(value)) throw new Error("The API returned an invalid JSON value.");
  return value;
}

export function isString(value: unknown): value is string {
  return typeof value === "string";
}

export function isBoolean(value: unknown): value is boolean {
  return typeof value === "boolean";
}

export function isNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

export function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(isString);
}
