import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api } from '@/lib/http.js';
import { t } from '@/i18n/index.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { type ApiFailureResult, type ApiResult, handleApiError, isApiErrorInstance } from './shared.js';

export interface TelegramActionApiResponse {
  success?: boolean;
  mode?: 'polling' | 'webhook';
  message?: string;
  error?: string;
  detail?: unknown;
  webhook?: {
    skipped?: boolean;
    [key: string]: unknown;
  };

  [key: string]: unknown;
}

export interface RotateTokenResponse {
  success?: boolean;
  message?: string;
  data?: {
    myToken?: string;
    rotatedAt?: string;
    notifyQueued?: boolean;
    configVersion?: number;
  };
}

export async function fetchSettings(): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const data = await api.get<Record<string, unknown>>(API_ENDPOINTS.SETTINGS);
    return { success: true, data };
  } catch (error) {
    return handleApiError(error, 'fetchSettings');
  }
}

export async function fetchPublicConfig(): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const headers =
      typeof window !== 'undefined' && window.location?.pathname
        ? { 'X-MiHub-Path': window.location.pathname }
        : undefined;
    const data = await api.get<Record<string, unknown>>(API_ENDPOINTS.PUBLIC_CONFIG, {
      timeoutMs: 8000,
      headers,
    });
    return { success: true, data };
  } catch (error) {
    return handleApiError(error, 'fetchPublicConfig');
  }
}

/**
 * 恢复出厂设置（仅限设置项，不删除节点和订阅组）
 * @returns 重置结果
 */
export async function resetSettings(): Promise<Record<string, unknown> | ApiFailureResult> {
  try {
    return await api.post<Record<string, unknown>>(API_ENDPOINTS.SETTINGS_RESET, undefined);
  } catch (error) {
    return handleApiError(error, 'resetSettings');
  }
}

export async function rotateMyToken(): Promise<RotateTokenResponse> {
  return await api.post<RotateTokenResponse>(API_ENDPOINTS.SETTINGS_ROTATE_TOKEN, {});
}

export async function testNotificationChannel(payload: {
  channel?: 'telegram' | 'webhook' | 'all';
  botToken?: string;
  chatId?: string;
  webhookUrl?: string;
  webhookSecret?: string;
  skipSavedSecret?: boolean;
}): Promise<TelegramActionApiResponse> {
  try {
    return await api.post<TelegramActionApiResponse>(API_ENDPOINTS.TEST_NOTIFICATION, payload);
  } catch (error) {
    if (isApiErrorInstance(error)) {
      return {
        success: false,
        error: extractErrorMessage(error, t('settings.telegramTestFailed')),
        detail: error.data?.detail ?? error.data,
      };
    }
    throw error;
  }
}

export async function setupTelegramPushBot(payload: {
  useSharedBot?: boolean;
  botToken?: string;
  webhookSecret: string;
  pollingMode?: boolean;
}): Promise<TelegramActionApiResponse> {
  try {
    return await api.post<TelegramActionApiResponse>(API_ENDPOINTS.TELEGRAM_SETUP, payload);
  } catch (error) {
    if (isApiErrorInstance(error)) {
      return {
        success: false,
        error: extractErrorMessage(error, t('settings.telegramSyncFailed')),
        detail: error.data ?? undefined,
      };
    }
    throw error;
  }
}
