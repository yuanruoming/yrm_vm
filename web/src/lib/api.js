let csrfToken = ''
let onUnauthorized = null

// Called when any protected request returns 401 (session expired): App shows the login page.
export function setUnauthorizedHandler(fn) {
  onUnauthorized = fn
}

export function setCsrfToken(token) {
  csrfToken = token || ''
}

export function getCsrfToken() {
  return csrfToken
}

export async function apiFetch(path, options = {}) {
  const method = (options.method || 'GET').toUpperCase()
  const headers = { ...(options.headers || {}) }

  if (!(options.body instanceof FormData) && !headers['Content-Type'] && options.body) {
    headers['Content-Type'] = 'application/json'
  }
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }

  const res = await fetch(path, { ...options, method, headers })
  const text = await res.text()
  let data = {}
  try {
    data = text ? JSON.parse(text) : {}
  } catch {
    data = { error: text }
  }
  if (res.status === 401 && onUnauthorized && !path.startsWith('/api/auth/')) {
    onUnauthorized()
  }
  if (!res.ok) {
    const msg = data.error || `Request failed (${res.status})`
    const err = new Error(msg.charAt(0).toUpperCase() + msg.slice(1))
    err.status = res.status
    err.data = data
    throw err
  }
  return data
}
