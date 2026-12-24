import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  DEFAULT_AGENT_PROBE_SETTINGS,
  executeAgentProbeBatch,
  executeTcpingBatch,
  probeRuntimeToPingResult,
  tcpingEntryToPingResult,
} from '@/composables/useNodeProbe.js';

const { mockRequest, mockApiPost } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockApiPost: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args: unknown[]) => mockRequest(...args),
  api: {
    post: (...args: unknown[]) => mockApiPost(...args),
  },
}));

describe('useNodeProbe batch helpers & mappers', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('normalizes NodeProbeRuntime with exit geo and speedMbps', () => {
    expect(
      probeRuntimeToPingResult(
        {
          status: 'ok',
          latency: 85,
          mode: 'agent',
          speedMbps: 120,
          probeMode: 'core',
          coreEngine: 'sing-box',
          testedAt: '2026-01-01T00:00:00.000Z',
        },
        {
          exitCountryCode: 'JP',
          exitIp: '1.2.3.4',
          exitAsn: 'AS1234',
          exitOrg: 'Tokyo IDC',
        },
      ),
    ).toEqual({
      status: 'ok',
      latency: 85,
      mode: 'agent',
      speedMbps: 120,
      probeMode: 'core',
      coreEngine: 'sing-box',
      country: 'JP',
      exitIp: '1.2.3.4',
      asn: 'AS1234',
      org: 'Tokyo IDC',
      testedAt: '2026-01-01T00:00:00.000Z',
    });

    expect(
      probeRuntimeToPingResult({
        status: 'unexpected' as unknown as 'error',
        latency: 'bad' as unknown as number,
        mode: 'other' as unknown as 'tcping',
        speedMbps: 0,
      }),
    ).toEqual({
      status: 'error',
      latency: -1,
      mode: 'tcping',
    });
  });

  it('normalizes tcping entries cleanly', () => {
    const res = tcpingEntryToPingResult(
      { status: 'timeout', latency: -1, message: 'timed out' },
      '2026-02-01T00:00:00.000Z',
    );
    expect(res).toEqual({
      status: 'timeout',
      latency: -1,
      mode: 'tcping',
      message: 'timed out',
      testedAt: '2026-02-01T00:00:00.000Z',
    });
  });

  it('runs executeAgentProbeBatch across chunks and stops remaining chunks on abort', async () => {
    const controller = new AbortController();
    mockRequest.mockImplementationOnce(async () => {
      controller.abort();
      return {
        success: true,
        probeCore: 'sing-box',
        testedAt: '2026-03-01T00:00:00.000Z',
        results: [
          { id: 'n1', url: 'vless://1', ok: true, latencyMs: 42 },
          { id: 'n2', url: 'vless://2', ok: true, latencyMs: 65 },
        ],
      };
    });

    const onChunk = vi.fn();
    const onAborted = vi.fn();
    const targets = [
      { id: 'n1', name: 'N1', url: 'vless://1' },
      { id: 'n2', name: 'N2', url: 'vless://2' },
      { id: 'n3', name: 'N3', url: 'vless://3' },
    ];

    const outcome = await executeAgentProbeBatch(targets, {
      mode: 'geo',
      settings: DEFAULT_AGENT_PROBE_SETTINGS,
      chunkSize: 2,
      signal: controller.signal,
      onChunk,
      onAborted,
    });

    expect(outcome.aborted).toBe(true);
    expect(onChunk).not.toHaveBeenCalled();
    expect(onAborted).toHaveBeenCalledTimes(1);
    expect(onAborted.mock.calls[0][0].map((t: { id: string }) => t.id)).toEqual(['n1', 'n2', 'n3']);
  });

  it('calls onError with remaining targets on non-abort failure in executeAgentProbeBatch', async () => {
    mockRequest
      .mockResolvedValueOnce({
        success: true,
        probeCore: 'xray',
        testedAt: '2026-03-01T00:00:00.000Z',
        results: [{ id: 'n1', url: 'vless://1', ok: true, latencyMs: 30 }],
      })
      .mockRejectedValueOnce(new Error('probe boom'));

    const onChunk = vi.fn();
    const onError = vi.fn();
    const targets = [
      { id: 'n1', name: 'N1', url: 'vless://1' },
      { id: 'n2', name: 'N2', url: 'vless://2' },
      { id: 'n3', name: 'N3', url: 'vless://3' },
    ];

    const outcome = await executeAgentProbeBatch(targets, {
      mode: 'geo',
      settings: DEFAULT_AGENT_PROBE_SETTINGS,
      chunkSize: 1,
      onChunk,
      onError,
    });

    expect(outcome.aborted).toBe(false);
    expect(outcome.error).toBe('probe boom');
    expect(outcome.okCount).toBe(1);
    expect(outcome.testedCount).toBe(1);
    expect(onChunk).toHaveBeenCalledTimes(1);
    expect(onError).toHaveBeenCalledTimes(1);
    expect(onError.mock.calls[0][0].map((t: { id: string }) => t.id)).toEqual(['n2', 'n3']);
  });

  it('runs executeTcpingBatch and continues after non-abort chunk errors', async () => {
    mockApiPost
      .mockRejectedValueOnce(new Error('network glitch'))
      .mockResolvedValueOnce({
        results: { t2: { status: 'ok', latency: 25 } },
        testedAt: '2026-03-01T00:00:00.000Z',
      });

    const onChunk = vi.fn();
    const onChunkError = vi.fn();

    const outcome = await executeTcpingBatch(
      [
        { id: 't1', host: '1.1.1.1', port: 443 },
        { id: 't2', host: '8.8.8.8', port: 443 },
      ],
      {
        chunkSize: 1,
        persist: false,
        onChunk,
        onChunkError,
      },
    );

    expect(outcome.aborted).toBe(false);
    expect(onChunkError).toHaveBeenCalledTimes(1);
    expect(onChunkError.mock.calls[0][0].map((t: { id: string }) => t.id)).toEqual(['t1']);
    expect(onChunk).toHaveBeenCalledTimes(1);
    expect(onChunk.mock.calls[0][1].results.t2).toEqual({ status: 'ok', latency: 25 });
  });
});
