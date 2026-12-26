export function requireFormData(body: BodyInit | null | undefined): FormData {
  if (!(body instanceof FormData)) throw new Error("Expected multipart request body");
  return body;
}

export function requireString(value: FormDataEntryValue | null): string {
  if (typeof value !== "string") throw new Error("Expected string form field");
  return value;
}

export function requireFetchCall(calls: readonly (readonly [RequestInfo | URL, RequestInit?])[], index = 0) {
  const call = calls[index];
  if (!call) throw new Error("Expected fetch request");
  return call;
}
