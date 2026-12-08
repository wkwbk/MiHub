import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { configureUnauthorizedHandler, downloadProtectedFile, request } from '@/lib/http.js';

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
    vi.useRealTimers();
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

  it('notifies unauthorized handler and throws APIError on 401 in downloadProtectedFile', async () => {
    const handler = vi.fn();
    configureUnauthorizedHandler(handler);

    await expect(downloadProtectedFile('/api/backup/export', 'backup.zip')).rejects.toMatchObject({
      name: 'APIError',
      status: 401,
    });
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith({
      url: '/api/backup/export',
      data: { error: 'Unauthorized' },
    });
  });

  it('aborts request when timeoutMs elapses and cleans up timers on settlement', async () => {
    vi.useFakeTimers();

    fetch.mockImplementationOnce(
      (_url, init) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => {
            reject(new DOMException('Aborted', 'AbortError'));
          });
        }),
    );

    const pending = request('/api/slow', { timeoutMs: 500 });
    const caught = expect(pending).rejects.toMatchObject({ name: 'AbortError' });
    await vi.advanceTimersByTimeAsync(500);
    await caught;
    expect(vi.getTimerCount()).toBe(0);

    fetch.mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }));
    await expect(request('/api/fast', { timeoutMs: 5000 })).resolves.toEqual({ ok: true });
    expect(vi.getTimerCount()).toBe(0);

    fetch.mockRejectedValueOnce(new Error('network failure'));
    await expect(request('/api/fail', { timeoutMs: 5000 })).rejects.toThrow('network failure');
    expect(vi.getTimerCount()).toBe(0);
  });
});
