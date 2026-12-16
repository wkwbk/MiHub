import { vi } from 'vitest';

export class MockAPIError extends Error {
  constructor(message, status = 500, data = null) {
    super(message);
    this.name = 'APIError';
    this.status = status;
    this.data = data;
  }
}

export function createHttpMock() {
  const api = {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    del: vi.fn(),
    delete: vi.fn(),
  };
  return {
    APIError: MockAPIError,
    api,
    request: vi.fn(),
    requestBlob: vi.fn(),
    downloadProtectedFile: vi.fn(),
    configureUnauthorizedHandler: vi.fn(),
    isApiError: (err) => err instanceof MockAPIError,
    isUnauthorizedApiError: (err) => err instanceof MockAPIError && err.status === 401,
  };
}
