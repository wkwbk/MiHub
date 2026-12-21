import { APIError } from '@/lib/http.js';
import { t } from '@/i18n/index.js';

export type ApiErrorType = 'auth' | 'server' | 'timeout' | 'network' | 'validation' | 'unknown';

export interface ApiFailureResult {
  success: false;
  error: string;
  errorType: ApiErrorType | string;
  status?: number | null;
  code?: string;
  data?: unknown;
}

export interface ApiSuccessResult<T = Record<string, unknown>> {
  success: true;
  data: T;
}

export type ApiResult<T = Record<string, unknown>> = ApiSuccessResult<T> | ApiFailureResult;

export function isApiErrorInstance(error: unknown): error is APIError {
  return typeof APIError === 'function' && error instanceof APIError;
}

export function extractHttpStatus(message = ''): number | null {
  const match = String(message).match(/HTTP\s+(\d{3})/i);
  return match ? Number(match[1]) : null;
}

export function formatHttpErrorMessage(status: number | null | undefined, message = ''): string {
  const normalizedMessage = String(message || '').trim();
  if (!status) return normalizedMessage;
  if (new RegExp(`^HTTP\\s+${status}\\b`, 'i').test(normalizedMessage)) {
    return normalizedMessage;
  }
  return `HTTP ${status}: ${normalizedMessage || `HTTP ${status}`}`;
}

/**
 * 统一的 API 错误处理辅助函数
 * @param error - 错误对象
 * @param context - 错误上下文
 * @returns 标准错误响应
 */
export function handleApiError(error: unknown, context = ''): ApiFailureResult {
  console.error(`[API Error - ${context}]`, error);

  let errorType: ApiErrorType = 'unknown';
  let errorMessage = t('subscriptions.unknownError');
  let status: number | null = null;
  let code: string | undefined;
  let data: unknown;

  if (isApiErrorInstance(error)) {
    status = error.status;
    if (error.data && typeof error.data === 'object') {
      data = error.data;
      if (typeof error.data.code === 'string' && error.data.code) {
        code = error.data.code;
      }
    }
    if (error.status === 401) {
      errorType = 'auth';
      errorMessage = t('settings.authFailedRelogin');
    } else {
      errorType = 'server';
      const message = error.message || `HTTP ${error.status}`;
      errorMessage = formatHttpErrorMessage(error.status, message);
    }
  } else if (error instanceof Error) {
    if (error.name === 'AbortError') {
      errorType = 'timeout';
      errorMessage = t('settings.requestTimeout');
    } else if (error.name === 'TypeError' && error.message.includes('fetch')) {
      errorType = 'network';
      errorMessage = t('settings.networkFailedGeneric');
    } else if (error.message.includes('HTTP')) {
      errorType = 'server';
      errorMessage = error.message;
    } else if (error.name === 'SyntaxError') {
      errorType = 'server';
      errorMessage = t('settings.serverResponseInvalid');
    } else {
      errorMessage = error.message || t('settings.operationFailed');
    }
  } else if (typeof error === 'string' && error) {
    errorMessage = error;
  } else {
    errorMessage = t('settings.operationFailed');
  }

  return {
    success: false,
    error: errorMessage,
    errorType,
    status,
    ...(code !== undefined ? { code } : {}),
    ...(data !== undefined ? { data } : {}),
  };
}

export function normalizeApiFailure(
  data: Record<string, unknown> | null | undefined,
  fallbackMessage = t('settings.operationFailed'),
): ApiFailureResult {
  const rawError = data?.error;
  const error = (typeof rawError === 'string' && rawError) || fallbackMessage;
  const rawStatus = data?.status;
  const status = typeof rawStatus === 'number' ? rawStatus : extractHttpStatus(error);
  const rawErrorType = data?.errorType;
  const errorType = typeof rawErrorType === 'string' && rawErrorType ? rawErrorType : status ? 'server' : 'unknown';

  return {
    success: false,
    error,
    errorType,
    status,
    data,
  };
}

export function isApiError(error: unknown): error is APIError {
  return isApiErrorInstance(error);
}

export function isUnauthorizedApiError(error: unknown): boolean {
  return isApiErrorInstance(error) && error.status === 401;
}
