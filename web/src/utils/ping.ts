import { api } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { isUdpOnlyProtocol } from '@/core/protocols/constants.js';

export { isUdpOnlyProtocol };

export interface TcpingTarget {
  id: string;
  host: string;
  port: number | string;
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
  testedAt?: string;
}

/**
 * 由服务端直接发起批量 TCPing 探测
 */
export async function tcpingNodes(
  targets: TcpingTarget[],
  timeoutMs = 3000,
  persist = true,
): Promise<TcpingResult> {
  if (!Array.isArray(targets) || targets.length === 0) {
    return { results: {} };
  }

  const data = await api.post<{ results?: Record<string, TcpingEntry>; testedAt?: string }>(
    API_ENDPOINTS.NODES_TCPING,
    {
      targets,
      timeoutMs,
      persist,
    },
  );
  return {
    results: data?.results || {},
    ...(typeof data?.testedAt === 'string' ? { testedAt: data.testedAt } : {}),
  };
}
