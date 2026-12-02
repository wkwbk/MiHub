import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { configureUnauthorizedHandler, request } from '@/lib/http.js';

describe('HTTP unauthorized handler', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: 'Unauthorized' }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );
  });

  afterEach(() => {
    configureUnauthorizedHandler(null);
    vi.unstubAllGlobals();
  });

  it('notifies the application once before throwing APIError', async () => {
    const handler = vi.fn();
    configureUnauthorizedHandler(handler);

    await expect(request('/api/data')).rejects.toMatchObject({
      name: 'APIError',
      status: 401,
    });
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith({
      url: '/api/data',
      data: { error: 'Unauthorized' },
    });
  });

  it('does not notify for successful responses', async () => {
    const handler = vi.fn();
    configureUnauthorizedHandler(handler);
    fetch.mockResolvedValueOnce(new Response(JSON.stringify({ success: true }), { status: 200 }));

    await expect(request('/api/data')).resolves.toEqual({ success: true });
    expect(handler).not.toHaveBeenCalled();
  });

  it('throws APIError when a 200 response returns HTML or invalid non-JSON text', async () => {
    fetch.mockResolvedValueOnce(
      new Response('<!doctype html><html><body>Bad Gateway</body></html>', {
        status: 200,
        headers: { 'Content-Type': 'text/html; charset=utf-8' },
      }),
    );

    await expect(request('/api/data')).rejects.toMatchObject({
      name: 'APIError',
      status: 200,
      data: {
        code: 'INVALID_JSON_RESPONSE',
        contentType: 'text/html; charset=utf-8',
      },
    });
  });

  it('allows empty 204 responses and resolves to null', async () => {
    fetch.mockResolvedValueOnce(new Response(null, { status: 204 }));

    await expect(request('/api/logout')).resolves.toBeNull();
  });
});
