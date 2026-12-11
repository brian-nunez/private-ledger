export async function api(path, options = {}) {
  const response = await fetch('/api/v1/' + path, {
    ...options,
    headers: { Accept: 'application/json', ...options.headers },
  });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error?.message ?? 'HTTP ' + response.status);
  }
  const body = await response.json();
  return body.data ?? body;
}
