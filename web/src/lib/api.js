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

async function send(path, options) {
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
  let data
  try {
    data = JSON.parse(text)
  } catch { /* cut off, or a page of the proxy instead of our answer */ }
  return { res, data }
}

export async function apiFetch(path, options = {}) {
  let { res, data } = await send(path, options)
  if (res.status === 403 && data?.error === 'invalid csrf token') {
    // Signed in again in another tab: the cookie is new, the token of this tab is not.
    const boot = (await send('/api/bootstrap', {})).data
    if (boot?.authenticated) {
      setCsrfToken(boot.csrfToken)
      ;({ res, data } = await send(path, options))
    }
  }
  if (res.status === 401 && onUnauthorized && !path.startsWith('/api/auth/')) {
    onUnauthorized()
  }
  if (!res.ok) {
    const msg = data?.error || `Request failed (${res.status})`
    const err = new Error(msg.charAt(0).toUpperCase() + msg.slice(1))
    err.status = res.status
    err.data = data || {}
    throw err
  }
  // No status, like a lost connection.
  if (data === undefined) throw new Error('No valid answer from the server')
  return data
}
