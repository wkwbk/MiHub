export interface ApiErrorData {
  message?: string;
  error?: string;
  code?: string;
  [key: string]: unknown;
}

export class APIError extends Error {
  status: number;
  data: ApiErrorData | null;

  constructor(message: string, status = 500, data: ApiErrorData | null = null) {
    super(message);
    this.name = 'APIError';
    this.status = status;
    this.data = data;
  }
}

export interface HttpRequestOptions extends RequestInit {
  timeoutMs?: number;
}

interface UnauthorizedContext {
  url: string;
  data: unknown;
}

export type UnauthorizedHandler = (context: UnauthorizedContext) => void;

let unauthorizedHandler: UnauthorizedHandler | null = null;

export function configureUnauthorizedHandler(handler: UnauthorizedHandler | null | undefined): void {
  unauthorizedHandler = typeof handler === 'function' ? handler : null;
}

const buildHeaders = (headers?: HeadersInit, body?: BodyInit | null): Headers => {
  if (headers instanceof Headers) {
    return headers;
  }
  const resolved = new Headers(headers || {});
  if (!resolved.has('Content-Type') && body !== undefined) {
    resolved.set('Content-Type', 'application/json');
  }
  return resolved;
};

const parseJson = async (response: Response): Promise<{ data: unknown; invalidJson: boolean }> => {
  const text = await response.text();
  if (!text.trim()) return { data: null, invalidJson: false };
  try {
    return { data: JSON.parse(text) as unknown, invalidJson: false };
  } catch {
    return { data: text, invalidJson: true };
  }
};

function asErrorData(value: unknown): ApiErrorData | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as ApiErrorData)
    : null;
}

function notifyUnauthorized(status: number, url: string, data: unknown): void {
  if (status !== 401) return;
  try {
    unauthorizedHandler?.({ url, data });
  } catch (error) {
    console.warn('[HTTP] Unauthorized handler failed:', error);
  }
}

function buildHttpError(status: number, data: unknown): APIError {
  const errorData = asErrorData(data);
  const message =
    (typeof errorData?.message === 'string' && errorData.message) ||
    (typeof errorData?.error === 'string' && errorData.error) ||
    `HTTP ${status}`;
  return new APIError(message, status, errorData);
}

export async function request<T = Record<string, unknown>>(
  url: string,
  options: HttpRequestOptions = {},
): Promise<T> {
  const { headers, body, timeoutMs, signal: callerSignal, ...rest } = options;
  let controller: AbortController | undefined;
  let timeoutId: ReturnType<typeof setTimeout> | undefined;
  let onCallerAbort: (() => void) | undefined;
  let effectiveSignal = callerSignal;

  if (typeof timeoutMs === 'number' && timeoutMs > 0) {
    controller = new AbortController();
    effectiveSignal = controller.signal;
    if (callerSignal) {
      if (callerSignal.aborted) {
        controller.abort(callerSignal.reason);
      } else {
        onCallerAbort = () => controller?.abort(callerSignal.reason);
        callerSignal.addEventListener('abort', onCallerAbort, { once: true });
      }
    }
    timeoutId = setTimeout(() => controller?.abort(), timeoutMs);
  }

  let response: Response;
  let data: unknown;
  let invalidJson: boolean;
  try {
    response = await fetch(url, {
      credentials: 'include',
      ...rest,
      signal: effectiveSignal,
      body,
      headers: buildHeaders(headers, body),
    });
    ({ data, invalidJson } = await parseJson(response));
  } finally {
    clearTimeout(timeoutId);
    if (callerSignal && onCallerAbort) {
      callerSignal.removeEventListener('abort', onCallerAbort);
    }
  }

  if (!response.ok) {
    notifyUnauthorized(response.status, url, data);
    throw buildHttpError(response.status, data);
  }

  if (invalidJson) {
    const contentType = response.headers?.get?.('content-type') || '';
    const preview = typeof data === 'string' ? data.trim().slice(0, 120) : '';
    throw new APIError(
      `Expected JSON response from ${url}, received ${contentType || 'non-JSON payload'}`,
      response.status,
      {
        code: 'INVALID_JSON_RESPONSE',
        contentType,
        preview,
      },
    );
  }

  return data as T;
}

const stringifyBody = (data: unknown): string | undefined =>
  data === undefined ? undefined : JSON.stringify(data);

export const api = {
  get: <T = Record<string, unknown>>(url: string, options: HttpRequestOptions = {}): Promise<T> =>
    request<T>(url, { ...options, method: 'GET' }),
  post: <T = Record<string, unknown>>(
    url: string,
    data?: unknown,
    options: HttpRequestOptions = {},
  ): Promise<T> => request<T>(url, { ...options, method: 'POST', body: stringifyBody(data) }),
  put: <T = Record<string, unknown>>(
    url: string,
    data?: unknown,
    options: HttpRequestOptions = {},
  ): Promise<T> => request<T>(url, { ...options, method: 'PUT', body: stringifyBody(data) }),
  patch: <T = Record<string, unknown>>(
    url: string,
    data?: unknown,
    options: HttpRequestOptions = {},
  ): Promise<T> => request<T>(url, { ...options, method: 'PATCH', body: stringifyBody(data) }),
  del: <T = Record<string, unknown>>(url: string, options: HttpRequestOptions = {}): Promise<T> =>
    request<T>(url, { ...options, method: 'DELETE' }),
};

export async function downloadProtectedFile(
  url: string,
  fallbackName: string,
): Promise<{ blob: Blob; filename: string }> {
  const response = await fetch(url, {
    method: 'GET',
    credentials: 'include',
  });
  if (!response.ok) {
    const { data } = await parseJson(response);
    notifyUnauthorized(response.status, url, data);
    throw buildHttpError(response.status, data);
  }
  const disposition = response.headers?.get?.('content-disposition') || '';
  const match = /filename\*?=(?:UTF-8''|")?([^";\r\n"]+)/i.exec(disposition);
  const rawFilename = match?.[1]?.trim();
  let filename = fallbackName;
  if (rawFilename) {
    try {
      filename = decodeURIComponent(rawFilename);
    } catch {
      filename = rawFilename;
    }
  }
  const blob = await response.blob();
  return { blob, filename };
}
