export async function api(path, options = {}) {
  const response = await fetch('/api/v1/' + path, {
    ...options,
    headers: { Accept: 'application/json', ...options.headers },
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    const failure = new Error(body?.error?.message ?? 'HTTP ' + response.status);
    failure.status = response.status;
    failure.code = body?.error?.code;
    throw failure;
  }
  const body = await response.json();
  return body.data ?? body;
}

export function send(path, method, data) {
  return api(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: data === undefined ? undefined : JSON.stringify(data),
  });
}
