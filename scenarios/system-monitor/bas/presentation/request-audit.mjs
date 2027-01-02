/** Keep browser response outcomes attached to the request that produced them. */
export function applicationErrorCode(body) {
  try {
    const error = JSON.parse(body)?.error;
    return error && typeof error.code === 'string' && error.code.trim() ? error.code : undefined;
  } catch {
    return undefined;
  }
}

export function createRequestAudit(entries) {
  const byRequest = new WeakMap();

  return {
    begin(request, entry) {
      if (!request || (typeof request !== 'object' && typeof request !== 'function')) {
        throw new TypeError('request audit requires a request object');
      }
      if (!entry || typeof entry !== 'object') {
        throw new TypeError('request audit requires an entry object');
      }
      entries.push(entry);
      byRequest.set(request, entry);
      return entry;
    },
    response(request, status, body = '') {
      const entry = byRequest.get(request);
      if (entry) {
        entry.status = status;
        const code = applicationErrorCode(body);
        if (code) entry.applicationError = code;
      }
    },
    failure(request, error) {
      const entry = byRequest.get(request);
      if (entry) entry.error = error || 'request failed';
    },
  };
}
