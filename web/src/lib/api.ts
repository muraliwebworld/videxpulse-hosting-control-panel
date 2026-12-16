export async function apiFetch(url: string, options: RequestInit = {}): Promise<Response> {
  const headers = new Headers(options.headers || {});
  if (!headers.has('Content-Type') && options.body && !(options.body instanceof FormData)) {
    headers.set('Content-Type', 'application/json');
  }

  const res = await fetch(url, { ...options, headers, credentials: 'same-origin' });
  if (res.status === 401) {
    window.dispatchEvent(new Event('vxpanel:unauthorized'));
  }
  return res;
}
