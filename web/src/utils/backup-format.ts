/**
 * 备份时间、体积及文件类型格式化工具函数。
 */

export function formatBackupTimestamp(iso?: string | null): string {
  const raw = typeof iso === 'string' ? iso.trim() : '';
  if (!raw) return '';
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export function formatBackupFileSize(bytes?: number): string {
  if (typeof bytes !== 'number' || Number.isNaN(bytes) || bytes <= 0) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function isSqliteBackupFile(file: { kind?: string; name?: string; path?: string }): boolean {
  if (file.kind === 'sqlite') return true;
  const candidate = (file.name || file.path || '').toLowerCase();
  return candidate.endsWith('.db.gz');
}
