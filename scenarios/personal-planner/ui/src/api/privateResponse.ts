import { decodeApiError, makeApiError } from "./client";

export function invalidResponse() {
  return makeApiError("invalid_response", "Planner returned an unexpected response", 502);
}

export async function readPrivateResponse<T>(response: Response, accepts: (value: unknown) => value is T): Promise<T> {
  if (!response.ok) throw await decodeApiError(response);
  return readResponseJson(response, accepts);
}

export async function readResponseJson(response: Response): Promise<unknown>;
export async function readResponseJson<T>(response: Response, accepts: (value: unknown) => value is T): Promise<T>;
export async function readResponseJson(response: Response, accepts?: (value: unknown) => boolean): Promise<unknown> {
  let value: unknown;
  try {
    value = await response.json();
  } catch (error) {
    if (error instanceof SyntaxError) throw invalidResponse();
    throw error;
  }
  if (accepts && !accepts(value)) throw invalidResponse();
  return value;
}

export function isArrayOf<T>(value: unknown, accepts: (item: unknown) => item is T): value is T[] {
  return Array.isArray(value) && value.every(accepts);
}

export async function readResponseList<T>(response: Response, decode: (value: unknown) => T): Promise<T[]> {
  const values = await readResponseJson(response);
  if (!Array.isArray(values)) throw invalidResponse();
  return values.map(decode);
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

export function isCount(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

export function isDigest(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{64}$/.test(value);
}
