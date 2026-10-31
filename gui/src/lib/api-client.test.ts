import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test';
import {
  ApiRequestError,
  configureApiClient,
  request,
  resetLegacyTokenPurgeForTests,
} from './api-client';

const originalFetch = global.fetch;

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('request()', () => {
  afterEach(() => {
    global.fetch = originalFetch;
  });

  test('resolves to the parsed, typed body on a 200 JSON response', async () => {
    const payload = { id: '1', name: 'Acme Corp.' };
    global.fetch = mock(() => Promise.resolve(jsonResponse(200, payload))) as unknown as typeof fetch;

    const result = await request<typeof payload>('/api/widgets/1');

    expect(result).toEqual(payload);
  });

  test('resolves to undefined on a 204 empty response without parsing a body', async () => {
    global.fetch = mock(() =>
      Promise.resolve(new Response(null, { status: 204 }))
    ) as unknown as typeof fetch;

    const result = await request('/api/widgets/1', { method: 'DELETE' });

    expect(result).toBeUndefined();
  });

  test('throws a network_error ApiRequestError when fetch rejects', async () => {
    global.fetch = mock(() => Promise.reject(new Error('fetch failed'))) as unknown as typeof fetch;

    await expect(request('/api/widgets/1')).rejects.toBeInstanceOf(ApiRequestError);

    global.fetch = mock(() => Promise.reject(new Error('fetch failed'))) as unknown as typeof fetch;
    try {
      await request('/api/widgets/1');
      throw new Error('expected request() to throw');
    } catch (err) {
      const apiErr = err as ApiRequestError;
      expect(apiErr.code).toBe('network_error');
      expect(apiErr.status).toBe(0);
    }
  });

  test('throws an ApiRequestError with the envelope fields on a non-2xx response', async () => {
    const envelope = {
      error: {
        code: 'not_found',
        message: 'Widget not found.',
        details: [{ field: 'id', code: 'unknown_id', message: 'No widget with this id.' }],
      },
    };
    global.fetch = mock(() => Promise.resolve(jsonResponse(404, envelope))) as unknown as typeof fetch;

    try {
      await request('/api/widgets/missing');
      throw new Error('expected request() to throw');
    } catch (err) {
      const apiErr = err as ApiRequestError;
      expect(apiErr).toBeInstanceOf(ApiRequestError);
      expect(apiErr.code).toBe(envelope.error.code);
      expect(apiErr.message).toBe(envelope.error.message);
      expect(apiErr.status).toBe(404);
      expect(apiErr.details).toEqual(envelope.error.details);
    }
  });
});

describe('default token storage and credentials', () => {
  beforeEach(() => {
    resetLegacyTokenPurgeForTests();
  });

  afterEach(() => {
    window.sessionStorage.removeItem('auth_token');
    window.localStorage.removeItem('auth_token');
    global.fetch = originalFetch;
  });

  function captureInit(): { init: () => RequestInit } {
    let captured: RequestInit = {};
    global.fetch = mock((_input: unknown, init?: RequestInit) => {
      captured = init ?? {};
      return Promise.resolve(jsonResponse(200, {}));
    }) as unknown as typeof fetch;
    return { init: () => captured };
  }

  test('sends the sessionStorage token as an Authorization: Bearer header', async () => {
    window.sessionStorage.setItem('auth_token', 'tab-token');
    const cap = captureInit();

    await request('/api/widgets/1');

    const headers = cap.init().headers as Record<string, string>;
    expect(headers['Authorization']).toBe('Bearer tab-token');
  });

  test('ignores a token left in localStorage', async () => {
    window.localStorage.setItem('auth_token', 'persisted-token');
    const cap = captureInit();

    await request('/api/widgets/1');

    const headers = cap.init().headers as Record<string, string>;
    expect(headers['Authorization']).toBeUndefined();
  });

  test('removes a legacy auth_token left in localStorage without sending it', async () => {
    window.localStorage.setItem('auth_token', 'persisted-token');
    const cap = captureInit();

    await request('/api/widgets/1');

    const headers = cap.init().headers as Record<string, string>;
    expect(headers['Authorization']).toBeUndefined();
    expect(window.localStorage.getItem('auth_token')).toBeNull();
  });

  test('purges the legacy localStorage token at most once across repeated getToken calls', async () => {
    const removeItem = mock(() => {});
    const original = Object.getOwnPropertyDescriptor(window, 'localStorage');
    Object.defineProperty(window, 'localStorage', {
      configurable: true,
      value: { removeItem },
    });
    try {
      captureInit();
      await request('/api/widgets/1');
      await request('/api/widgets/2');
      await request('/api/widgets/3');
      expect(removeItem).toHaveBeenCalledTimes(1);
    } finally {
      if (original) Object.defineProperty(window, 'localStorage', original);
    }
  });

  test('still returns the sessionStorage token when localStorage access throws', async () => {
    window.sessionStorage.setItem('auth_token', 'tab-token');
    const original = Object.getOwnPropertyDescriptor(window, 'localStorage');
    Object.defineProperty(window, 'localStorage', {
      configurable: true,
      get() {
        throw new Error('SecurityError');
      },
    });
    try {
      const cap = captureInit();
      await request('/api/widgets/1');
      const headers = cap.init().headers as Record<string, string>;
      expect(headers['Authorization']).toBe('Bearer tab-token');
    } finally {
      if (original) Object.defineProperty(window, 'localStorage', original);
    }
  });

  test('still returns the sessionStorage token when localStorage is null', async () => {
    window.sessionStorage.setItem('auth_token', 'tab-token');
    const original = Object.getOwnPropertyDescriptor(window, 'localStorage');
    Object.defineProperty(window, 'localStorage', { configurable: true, value: null });
    try {
      const cap = captureInit();
      await request('/api/widgets/1');
      const headers = cap.init().headers as Record<string, string>;
      expect(headers['Authorization']).toBe('Bearer tab-token');
    } finally {
      if (original) Object.defineProperty(window, 'localStorage', original);
    }
  });

  test('sends credentials: omit on every request', async () => {
    const cap = captureInit();

    await request('/api/widgets/1');

    expect(cap.init().credentials).toBe('omit');
  });

  test('credentials: omit cannot be overridden by the caller', async () => {
    const cap = captureInit();

    await request('/api/widgets/1', { credentials: 'include' });

    expect(cap.init().credentials).toBe('omit');
  });
});

describe('unauthenticatedRedirectUrl', () => {
  const originalLocation = window.location;
  let hrefAssignments: string[];

  function respond401(): void {
    global.fetch = mock(() =>
      Promise.resolve(jsonResponse(401, { error: { code: 'unauthenticated', message: 'No.' } }))
    ) as unknown as typeof fetch;
  }

  async function fire401(options: { skipAuthRedirect?: boolean } = {}): Promise<void> {
    respond401();
    await expect(request('/api/widgets/1', options)).rejects.toBeInstanceOf(ApiRequestError);
  }

  beforeEach(() => {
    hrefAssignments = [];
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: 'http://localhost',
        set href(value: string) {
          hrefAssignments.push(value);
        },
        get href() {
          return 'http://localhost/';
        },
      },
    });
    window.sessionStorage.setItem('auth_token', 'tok');
  });

  afterEach(() => {
    configureApiClient({ unauthenticatedRedirectUrl: '/auth/login' });
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
    window.sessionStorage.removeItem('auth_token');
    global.fetch = originalFetch;
  });

  test('defaults to /auth/login and clears the token', async () => {
    await fire401();

    expect(hrefAssignments).toEqual(['/auth/login']);
    expect(window.sessionStorage.getItem('auth_token')).toBeNull();
  });

  test('a 401 also purges a legacy localStorage auth_token', async () => {
    window.localStorage.setItem('auth_token', 'persisted-token');
    await fire401();

    expect(hrefAssignments).toEqual(['/auth/login']);
    expect(window.localStorage.getItem('auth_token')).toBeNull();
  });

  test.each([
    ['throws', { get: () => { throw new Error('SecurityError'); } }],
    ['is null', { value: null }],
  ] as const)('a 401 still clears sessionStorage and redirects when localStorage %s', async (_n, desc) => {
    const original = Object.getOwnPropertyDescriptor(window, 'localStorage');
    Object.defineProperty(window, 'localStorage', { configurable: true, ...desc });
    try {
      await fire401();
      expect(hrefAssignments).toEqual(['/auth/login']);
      expect(window.sessionStorage.getItem('auth_token')).toBeNull();
    } finally {
      if (original) Object.defineProperty(window, 'localStorage', original);
    }
  });

  test('navigates to a configured same-origin path', async () => {
    configureApiClient({ unauthenticatedRedirectUrl: '/login' });
    await fire401();

    expect(hrefAssignments).toEqual(['/login']);
    expect(window.sessionStorage.getItem('auth_token')).toBeNull();
  });

  test('navigates to a configured absolute https URL', async () => {
    const url = 'https://manager.example.test/login?return=%2Fopen%2F1';
    configureApiClient({ unauthenticatedRedirectUrl: url });
    await fire401();

    expect(hrefAssignments).toEqual([url]);
  });

  test('skipAuthRedirect does not navigate', async () => {
    configureApiClient({ unauthenticatedRedirectUrl: '/login' });
    await fire401({ skipAuthRedirect: true });

    expect(hrefAssignments).toEqual([]);
  });

  test('later allowedOrigins or auth-only calls do not reset the URL', async () => {
    configureApiClient({ unauthenticatedRedirectUrl: '/login' });
    configureApiClient({ allowedOrigins: ['http://localhost'] });
    configureApiClient({ getToken: () => 'tok' });
    try {
      await fire401();

      expect(hrefAssignments).toEqual(['/login']);
    } finally {
      // The origin guard has no reset API (omitting allowedOrigins keeps the
      // value); 'http://localhost' matches the stubbed window.location origin,
      // so later relative requests in this file stay allowed.
      configureApiClient({ getToken: () => window.sessionStorage.getItem('auth_token') });
    }
  });

  test.each([
    ['//evil.test'],
    ['javascript:alert(1)'],
    ['login'],
    ['/a\\b'],
    ['ftp://x'],
    ['/login\nfoo'],
    ['https://user:pw@host.test/login'],
    ['https://user@host.test/'],
  ])('rejects invalid value %p with TypeError and leaves config intact', async (value) => {
    configureApiClient({ unauthenticatedRedirectUrl: '/login' });

    expect(() => configureApiClient({ unauthenticatedRedirectUrl: value })).toThrow(TypeError);
    await fire401();

    expect(hrefAssignments).toEqual(['/login']);
  });

  test('an invalid value rejects the whole call including other fields', async () => {
    const onUnauthenticated = mock(() => {});
    expect(() =>
      configureApiClient({ unauthenticatedRedirectUrl: 'login', onUnauthenticated })
    ).toThrow(TypeError);
    await fire401();

    expect(onUnauthenticated).not.toHaveBeenCalled();
    expect(hrefAssignments).toEqual(['/auth/login']);
  });

  test('a custom onUnauthenticated wins and the URL is not used', async () => {
    const onUnauthenticated = mock(() => {});
    configureApiClient({ unauthenticatedRedirectUrl: '/login', onUnauthenticated });
    try {
      await fire401();

      expect(onUnauthenticated).toHaveBeenCalledTimes(1);
      expect(hrefAssignments).toEqual([]);
    } finally {
      // The default handler is not exported, so a mirror is installed to
      // restore its behavior. Kept as the last test because the mirror pins
      // the URL and would mask later unauthenticatedRedirectUrl changes.
      configureApiClient({
        onUnauthenticated: () => {
          window.sessionStorage.removeItem('auth_token');
          window.location.href = '/auth/login';
        },
      });
    }
  });
});
