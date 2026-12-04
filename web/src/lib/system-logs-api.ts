import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { APIError, request } from './http.js';

export type SystemLogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface SystemLogEntry {
  seq: number;
  time: string;
  level: string;
  module: string;
  message: string;
  reqId?: string;
  attrs?: Record<string, unknown>;
}

export interface SystemLogFileInfo {
  name: string;
  size: number;
  modTime: string;
  current: boolean;
}

export interface SystemLogsData {
  entries: SystemLogEntry[];
  total: number;
  hasMore: boolean;
  level: SystemLogLevel | string;
  format: string;
  logHttpAll: boolean;
  logFile?: string;
  bufferSize: number;
  bufferCap: number;
  files?: SystemLogFileInfo[];
}

export interface SystemLogsQueryParams {
  level?: string;
  module?: string;
  q?: string;
  reqId?: string;
  limit?: number;
  beforeSeq?: number;
}

export interface SystemLogSettingsUpdate {
  level?: SystemLogLevel;
  logHttpAll?: boolean;
}

export interface SystemLogSettingsResponse {
  success: boolean;
  data: {
    level: SystemLogLevel | string;
    logHttpAll: boolean;
    format: string;
  };
}

export interface FrontendErrorReport {
  id: string;
  receivedAt?: string;
  timestamp?: number;
  message?: string;
  context?: string;
  stack?: string;
  url?: string;
  userAgent?: string;
  additionalData?: unknown;
  origin?: string;
  ip?: string;
}

export interface AuditLogEntry {
  id: string;
  timestamp: number;
  action: string;
  category: string;
  actor: string;
  ip: string;
  reqId?: string;
  target?: string;
  status: string;
  detail?: Record<string, unknown>;
}

export interface AuditLogsData {
  entries: AuditLogEntry[];
  total: number;
}

export interface AuditLogsQueryParams {
  category?: string;
  action?: string;
  status?: string;
  q?: string;
  limit?: number;
  offset?: number;
}

function buildQueryString(params: SystemLogsQueryParams = {}): string {
  const qs = new URLSearchParams();
  if (params.level && params.level !== 'all') qs.set('level', params.level);
  if (params.module && params.module !== 'all') qs.set('module', params.module);
  if (params.q && params.q.trim()) qs.set('q', params.q.trim());
  if (params.reqId && params.reqId.trim()) qs.set('reqId', params.reqId.trim());
  if (typeof params.limit === 'number' && params.limit > 0) qs.set('limit', String(params.limit));
  if (typeof params.beforeSeq === 'number' && params.beforeSeq > 0) qs.set('beforeSeq', String(params.beforeSeq));
  const encoded = qs.toString();
  return encoded ? `?${encoded}` : '';
}

export async function fetchSystemLogs(params: SystemLogsQueryParams = {}): Promise<SystemLogsData> {
  const res = await request<{ success?: boolean; data?: SystemLogsData }>(
    `${API_ENDPOINTS.SYSTEM_LOGS}${buildQueryString(params)}`,
  );
  return (
    res.data || {
      entries: [],
      total: 0,
      hasMore: false,
      level: 'info',
      format: 'text',
      logHttpAll: false,
      bufferSize: 0,
      bufferCap: 2000,
      files: [],
    }
  );
}

export async function clearSystemLogs(): Promise<{ success?: boolean }> {
  return request<{ success?: boolean }>(API_ENDPOINTS.SYSTEM_LOGS, {
    method: 'DELETE',
  });
}

export async function updateSystemLogSettings(
  payload: SystemLogSettingsUpdate,
): Promise<SystemLogSettingsResponse['data']> {
  const res = await request<SystemLogSettingsResponse>(API_ENDPOINTS.SYSTEM_LOGS_LEVEL, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
  return res.data;
}

export async function downloadSystemLogFile(
  file?: string,
): Promise<{ blob: Blob; filename: string }> {
  const qs = file && file.trim() ? `?file=${encodeURIComponent(file.trim())}` : '';
  const response = await fetch(`${API_ENDPOINTS.SYSTEM_LOGS_DOWNLOAD}${qs}`, {
    method: 'GET',
    credentials: 'include',
  });
  if (!response.ok) {
    let message = `HTTP ${response.status}`;
    try {
      const payload = (await response.json()) as { message?: string; error?: string };
      if (payload?.message) message = payload.message;
      else if (payload?.error) message = payload.error;
    } catch {
      // ignore non-json error bodies
    }
    throw new APIError(message, response.status);
  }

  const disposition = response.headers.get('content-disposition') || '';
  const match = disposition.match(/filename\*?=(?:UTF-8'')?["']?([^"';]+)["']?/i);
  const filename = match?.[1]?.trim() || (file ? `mihub-${file}` : 'mihub-master.log');
  const blob = await response.blob();
  return { blob, filename };
}

export async function fetchErrorReports(): Promise<FrontendErrorReport[]> {
  const res = await request<{ success?: boolean; data?: FrontendErrorReport[] }>(
    API_ENDPOINTS.SYSTEM_ERROR_REPORTS,
  );
  return Array.isArray(res.data) ? res.data : [];
}

export async function clearErrorReports(): Promise<{ success?: boolean }> {
  return request<{ success?: boolean }>(API_ENDPOINTS.SYSTEM_ERROR_REPORTS, {
    method: 'DELETE',
  });
}

export async function fetchAuditLogs(params: AuditLogsQueryParams = {}): Promise<AuditLogsData> {
  const qs = new URLSearchParams();
  if (params.category && params.category !== 'all') qs.set('category', params.category);
  if (params.action && params.action !== 'all') qs.set('action', params.action);
  if (params.status && params.status !== 'all') qs.set('status', params.status);
  if (params.q && params.q.trim()) qs.set('q', params.q.trim());
  if (typeof params.limit === 'number' && params.limit > 0) qs.set('limit', String(params.limit));
  if (typeof params.offset === 'number' && params.offset > 0) qs.set('offset', String(params.offset));
  const suffix = qs.toString() ? `?${qs.toString()}` : '';
  const res = await request<{ success?: boolean; data?: AuditLogsData }>(
    `${API_ENDPOINTS.SYSTEM_AUDIT_LOGS}${suffix}`,
  );
  return res.data || { entries: [], total: 0 };
}

export async function clearAuditLogs(): Promise<{ success?: boolean }> {
  return request<{ success?: boolean }>(API_ENDPOINTS.SYSTEM_AUDIT_LOGS, {
    method: 'DELETE',
  });
}

export async function downloadDiagnosticsBundle(): Promise<{ blob: Blob; filename: string }> {
  const response = await fetch(API_ENDPOINTS.SYSTEM_DIAGNOSTICS_BUNDLE, {
    method: 'GET',
    credentials: 'include',
  });
  if (!response.ok) {
    let message = `HTTP ${response.status}`;
    try {
      const payload = (await response.json()) as { message?: string; error?: string };
      if (payload?.message) message = payload.message;
      else if (payload?.error) message = payload.error;
    } catch {
      // ignore non-json body
    }
    throw new APIError(message, response.status);
  }

  const disposition = response.headers.get('content-disposition') || '';
  const match = disposition.match(/filename\*?=(?:UTF-8'')?["']?([^"';]+)["']?/i);
  const filename = match?.[1]?.trim() || 'mihub-diagnostics.zip';
  const blob = await response.blob();
  return { blob, filename };
}
