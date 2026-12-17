import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type { NodeNetworkRuntime } from '@/core/types.js';

/**
 * 将测速 Mbps 数值格式化为 MB/s 字符串（1 MB/s = 8 Mbps）
 */
export function formatSpeedMBs(speedMbps?: number, compact = false): string {
  if (typeof speedMbps !== 'number' || !Number.isFinite(speedMbps) || speedMbps <= 0) {
    return '';
  }
  const mbPerSec = speedMbps / 8;
  const value = mbPerSec >= 100 ? mbPerSec.toFixed(0) : mbPerSec >= 10 ? mbPerSec.toFixed(1) : mbPerSec.toFixed(2);
  return compact ? `${value}MB/s` : `${value} MB/s`;
}

export interface TcpingTarget {
  id: string;
  host: string;
  port: number | string;
  url?: string;
}

export interface TcpingEntry {
  status?: string;
  latency?: number;
  message?: string;
  testedAt?: string;

  [key: string]: unknown;
}

export interface TcpingResult {
  results: Record<string, TcpingEntry>;
  networks?: Record<string, NodeNetworkRuntime>;
  testedAt?: string;
}

/**
 * 由服务端直接发起批量 TCPing 探测
 */
export async function tcpingNodes(
  targets: TcpingTarget[],
  timeoutMs = 3000,
  persist = true,
  options?: { signal?: AbortSignal; includeEntry?: boolean; refreshEntry?: boolean },
): Promise<TcpingResult> {
  if (!Array.isArray(targets) || targets.length === 0) {
    return { results: {} };
  }

  const data = await api.post<{
    results?: Record<string, TcpingEntry>;
    networks?: Record<string, NodeNetworkRuntime>;
    testedAt?: string;
  }>(
    API_ENDPOINTS.NODES_TCPING,
    {
      targets,
      timeoutMs,
      persist,
      ...(options?.includeEntry ? { includeEntry: true } : {}),
      ...(options?.refreshEntry ? { refreshEntry: true } : {}),
    },
    options?.signal ? { signal: options.signal } : {},
  );
  return {
    results: data?.results || {},
    ...(data?.networks ? { networks: data.networks } : {}),
    ...(typeof data?.testedAt === 'string' ? { testedAt: data.testedAt } : {}),
  };
}
