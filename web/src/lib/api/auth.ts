import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api } from '@/lib/http.js';
import { t } from '@/i18n/index.js';
import { type ApiResult, handleApiError, isApiErrorInstance } from './shared.js';

export async function login(
  password: string,
  turnstileToken = '',
  totpCode = '',
  preAuthToken = '',
): Promise<ApiResult<Record<string, unknown>>> {
  try {
    const payload: {
      password?: string;
      turnstileToken?: string;
      totpCode?: string;
      preAuthToken?: string;
    } = {};
    if (preAuthToken) {
      payload.preAuthToken = preAuthToken;
    } else {
      payload.password = password;
    }
    if (turnstileToken) {
      payload.turnstileToken = turnstileToken;
    }
    if (totpCode) {
      payload.totpCode = totpCode;
    }
    const data = await api.post<Record<string, unknown>>(API_ENDPOINTS.LOGIN, payload);
    return { success: true, data };
  } catch (error) {
    if (isApiErrorInstance(error) && (error.status === 401 || error.status === 400)) {
      return {
        success: false,
        error: (typeof error.data?.error === 'string' && error.data.error) || t('settings.loginFailed'),
        errorType: error.status === 401 ? 'auth' : 'validation',
        code: typeof error.data?.code === 'string' ? error.data.code : undefined,
        data: error.data,
      };
    }
    return handleApiError(error, 'login');
  }
}

export async function logoutSession(): Promise<void> {
  await api.post(API_ENDPOINTS.LOGOUT);
}

export async function checkAdminSession(): Promise<void> {
  await api.get(API_ENDPOINTS.DATA);
}
