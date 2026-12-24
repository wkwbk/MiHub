import { computed } from 'vue';
import { storeToRefs } from 'pinia';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type {
  NodeNetworkRuntime,
  NodeProbeConfig,
  NodeProbeEngine,
  NodeProbePreset,
  NodeProbeRuntime,
} from '@/core/types.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import {
  DEFAULT_NODE_PROBE_CONFIG,
  DEFAULT_PROBE_DOWNLOAD_URL,
  DEFAULT_PROBE_URL,
} from '@/core/domain/default-settings.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api, request } from '@/lib/http.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { tcpingNodes, type TcpingEntry } from '@/utils/ping.js';
import { t } from '@/i18n/index.js';

export type { NodeProbeConfig, NodeProbeEngine, NodeProbePreset };
export type PingMode = 'tcping' | 'agent';
export type AgentProbeMode = 'latency' | 'geo' | 'speed';

export function isNodeProbeEngine(val: string | null | undefined): val is NodeProbeEngine {
  return val === 'auto' || val === 'sing-box' || val === 'xray' || val === 'mihomo';
}

export const PROBE_TEST_URL_OPTIONS = [
  'https://www.gstatic.com/generate_204',
  'https://cp.cloudflare.com/generate_204',
  'https://www.google.com/generate_204',
  'https://connectivitycheck.gstatic.com/generate_204',
] as const;

export const PROBE_DOWNLOAD_URL_OPTIONS = [
  'https://cachefly.cachefly.net/10mb.test',
  'https://cachefly.cachefly.net/50mb.test',
  'https://cachefly.cachefly.net/100mb.test',
  'https://speed.cloudflare.com/__down?bytes=10000000',
  'https://speed.cloudflare.com/__down?bytes=25000000',
  'https://speed.cloudflare.com/__down?bytes=50000000',
  'https://proof.ovh.net/files/10Mb.dat',
] as const;

export const PROBE_CONCURRENCY_OPTIONS = [1, 2, 3, 4, 6, 8, 10] as const;
export const PROBE_TIMEOUT_OPTIONS = [5, 8, 10, 15, 20, 30] as const;

export function isNodeProbePreset(val: string | null | undefined): val is NodeProbePreset {
  return val === 'inspect' || val === 'tcping' || val === 'standard' || val === 'speed';
}

export interface AgentProbeSettings {
  engine?: NodeProbeEngine;
  testUrl: string;
  downloadUrl: string;
  speedConcurrency: number;
  speedTimeoutSec: number;
}

export const DEFAULT_AGENT_PROBE_SETTINGS: AgentProbeSettings = {
  engine: 'auto',
  testUrl: DEFAULT_PROBE_URL,
  downloadUrl: DEFAULT_PROBE_DOWNLOAD_URL,
  speedConcurrency: DEFAULT_NODE_PROBE_CONFIG.speedConcurrency,
  speedTimeoutSec: DEFAULT_NODE_PROBE_CONFIG.speedTimeoutSec,
};

export function normalizeAgentProbeSettings(raw?: Partial<AgentProbeSettings> | null): AgentProbeSettings {
  const engine: NodeProbeEngine = isNodeProbeEngine(raw?.engine) ? raw.engine : 'auto';
  const testUrl =
    typeof raw?.testUrl === 'string' && raw.testUrl.trim() ? raw.testUrl.trim() : DEFAULT_AGENT_PROBE_SETTINGS.testUrl;
  const downloadUrl =
    typeof raw?.downloadUrl === 'string' && raw.downloadUrl.trim()
      ? raw.downloadUrl.trim()
      : DEFAULT_AGENT_PROBE_SETTINGS.downloadUrl;
  const conc = Number(raw?.speedConcurrency);
  const speedConcurrency = Number.isFinite(conc)
    ? Math.min(10, Math.max(1, Math.round(conc)))
    : DEFAULT_AGENT_PROBE_SETTINGS.speedConcurrency;
  const timeout = Number(raw?.speedTimeoutSec);
  const speedTimeoutSec = Number.isFinite(timeout)
    ? Math.min(30, Math.max(3, Math.round(timeout)))
    : DEFAULT_AGENT_PROBE_SETTINGS.speedTimeoutSec;
  return { engine, testUrl, downloadUrl, speedConcurrency, speedTimeoutSec };
}

export function normalizeNodeProbeConfig(raw?: Partial<NodeProbeConfig> | null): NodeProbeConfig {
  const preset = isNodeProbePreset(raw?.preset) ? raw.preset : DEFAULT_NODE_PROBE_CONFIG.preset;
  const settings = normalizeAgentProbeSettings(raw);
  return { preset, ...settings };
}

export interface PingResult {
  status: 'ok' | 'timeout' | 'error' | 'unsupported' | 'loading';
  latency: number;
  mode: PingMode;
  message?: string;
  country?: string;
  exitIp?: string;
  asn?: string;
  org?: string;
  speedMbps?: number;
  speedError?: string;
  coreEngine?: string;
  probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
  testedAt?: string;
}

export interface AgentProbeApiItem {
  id?: string;
  name?: string;
  url: string;
  ok: boolean;
  latencyMs: number;
  probeMode?: 'core' | 'tcp-fallback' | 'unsupported';
  coreEngine?: string;
  exitIp?: string;
  country?: string;
  asn?: string;
  org?: string;
  speedMbps?: number;
  speedError?: string;
  error?: string;
}

export function isAbortError(error: unknown): boolean {
  return (
    (error instanceof Error && error.name === 'AbortError') ||
    (typeof error === 'object' && error !== null && (error as { name?: unknown }).name === 'AbortError')
  );
}

export function normalizeTcpingToRuntime(entry: TcpingEntry | undefined, fallbackTestedAt: string): NodeProbeRuntime {
  const rawStatus = entry?.status || 'error';
  const status: NodeProbeRuntime['status'] =
    rawStatus === 'ok' || rawStatus === 'timeout' || rawStatus === 'unsupported' ? rawStatus : 'error';
  return {
    status,
    latency: typeof entry?.latency === 'number' ? entry.latency : -1,
    mode: 'tcping',
    ...(typeof entry?.message === 'string' && entry.message ? { message: entry.message } : {}),
    testedAt: typeof entry?.testedAt === 'string' && entry.testedAt ? entry.testedAt : fallbackTestedAt,
  };
}

export function probeRuntimeToPingResult(
  probe: Pick<
    NodeProbeRuntime,
    'status' | 'latency' | 'mode' | 'message' | 'speedMbps' | 'speedError' | 'probeMode' | 'coreEngine' | 'testedAt'
  >,
  network?: Pick<NodeNetworkRuntime, 'exitCountryCode' | 'exitIp' | 'exitAsn' | 'exitOrg'> | null,
): PingResult {
  const rawStatus: string = probe.status;
  const status: PingResult['status'] =
    rawStatus === 'ok' || rawStatus === 'timeout' || rawStatus === 'unsupported' || rawStatus === 'loading'
      ? rawStatus
      : 'error';
  return {
    status,
    latency: typeof probe.latency === 'number' ? probe.latency : -1,
    mode: probe.mode === 'agent' ? 'agent' : 'tcping',
    ...(probe.message ? { message: probe.message } : {}),
    ...(typeof probe.speedMbps === 'number' && probe.speedMbps > 0 ? { speedMbps: probe.speedMbps } : {}),
    ...(probe.speedError ? { speedError: probe.speedError } : {}),
    ...(probe.probeMode ? { probeMode: probe.probeMode } : {}),
    ...(probe.coreEngine ? { coreEngine: probe.coreEngine } : {}),
    ...(network?.exitCountryCode ? { country: network.exitCountryCode } : {}),
    ...(network?.exitIp ? { exitIp: network.exitIp } : {}),
    ...(network?.exitAsn ? { asn: network.exitAsn } : {}),
    ...(network?.exitOrg ? { org: network.exitOrg } : {}),
    ...(probe.testedAt ? { testedAt: probe.testedAt } : {}),
  };
}

export function tcpingEntryToPingResult(entry?: TcpingEntry, fallbackTestedAt?: string): PingResult {
  const rawStatus = entry?.status || 'error';
  const status: PingResult['status'] =
    rawStatus === 'ok' || rawStatus === 'timeout' || rawStatus === 'unsupported' || rawStatus === 'loading'
      ? rawStatus
      : 'error';
  return {
    status,
    latency: typeof entry?.latency === 'number' ? entry.latency : -1,
    mode: 'tcping',
    ...(entry?.message ? { message: entry.message } : {}),
    testedAt: entry?.testedAt || fallbackTestedAt || new Date().toISOString(),
  };
}

export function normalizeAgentProbeToRuntime(
  item: AgentProbeApiItem | undefined,
  fallbackCore: string | undefined,
  testedAt: string,
): NodeProbeRuntime {
  if (!item) {
    return {
      status: 'error',
      latency: -1,
      mode: 'agent',
      ...(fallbackCore ? { coreEngine: fallbackCore } : {}),
      ...(testedAt ? { testedAt } : {}),
    };
  }
  return {
    status: item.ok ? 'ok' : item.probeMode === 'unsupported' ? 'unsupported' : 'error',
    latency: item.ok ? Math.max(1, Math.round(item.latencyMs || 0)) : -1,
    mode: 'agent',
    ...(item.ok ? {} : { message: item.error || t('manualNodes.connectivityFailed') }),
    ...(typeof item.speedMbps === 'number' && item.speedMbps > 0 ? { speedMbps: item.speedMbps } : {}),
    ...(typeof item.speedError === 'string' && item.speedError ? { speedError: item.speedError } : {}),
    ...(item.coreEngine || fallbackCore ? { coreEngine: item.coreEngine || fallbackCore } : {}),
    ...(item.probeMode ? { probeMode: item.probeMode } : {}),
    ...(testedAt ? { testedAt } : {}),
  };
}

let persistTimer: ReturnType<typeof setTimeout> | null = null;

function schedulePersistNodeProbeConfig(
  next: NodeProbeConfig,
  saveSettings: ReturnType<typeof useDataStore>['saveSettings'] | undefined,
): void {
  if (persistTimer) {
    clearTimeout(persistTimer);
    persistTimer = null;
  }
  if (typeof saveSettings !== 'function') return;
  persistTimer = setTimeout(() => {
    persistTimer = null;
    void Promise.resolve(saveSettings({ nodeProbeConfig: next }, { silent: true, preferencesOnly: true })).catch(
      () => {},
    );
  }, 300);
}

export function useProbePreferences() {
  const agentStore = useAgentStore();
  const dataStore = useDataStore();
  const settingsStore = useSettingsStore();
  const { showToast } = useToastStore();
  const { availableProbeCores, isLoadingProbeCores } = storeToRefs(agentStore);

  const nodeProbeConfig = computed<NodeProbeConfig>(() =>
    normalizeNodeProbeConfig(settingsStore.config?.nodeProbeConfig),
  );
  const probePreset = computed<NodeProbePreset>(() => nodeProbeConfig.value.preset);
  const pingMode = computed<PingMode>(() =>
    nodeProbeConfig.value.preset === 'standard' || nodeProbeConfig.value.preset === 'speed' ? 'agent' : 'tcping',
  );
  const agentProbeMode = computed<AgentProbeMode>(() => (nodeProbeConfig.value.preset === 'speed' ? 'speed' : 'geo'));
  const agentProbeSettings = computed<AgentProbeSettings>(() => ({
    engine: isNodeProbeEngine(nodeProbeConfig.value.engine) ? nodeProbeConfig.value.engine : 'auto',
    testUrl: nodeProbeConfig.value.testUrl,
    downloadUrl: nodeProbeConfig.value.downloadUrl,
    speedConcurrency: nodeProbeConfig.value.speedConcurrency,
    speedTimeoutSec: nodeProbeConfig.value.speedTimeoutSec,
  }));

  function updateNodeProbeConfig(patch: Partial<NodeProbeConfig>): void {
    const next = normalizeNodeProbeConfig({ ...nodeProbeConfig.value, ...patch });
    settingsStore.updateConfig({ nodeProbeConfig: next });
    schedulePersistNodeProbeConfig(next, dataStore.saveSettings);
  }

  function setProbePreset(preset: NodeProbePreset): void {
    const next: NodeProbePreset = isNodeProbePreset(preset) ? preset : 'tcping';
    if (
      (next === 'standard' || next === 'speed') &&
      availableProbeCores.value !== null &&
      availableProbeCores.value.length === 0
    ) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }
    updateNodeProbeConfig({ preset: next });
  }

  function setPingMode(mode: string): void {
    const next: PingMode = mode === 'agent' ? 'agent' : 'tcping';
    if (next === 'agent' && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }
    updateNodeProbeConfig({ preset: next === 'agent' ? 'standard' : 'tcping' });
  }

  async function refreshProbeCores(force = true): Promise<string[] | null> {
    const detected = await agentStore.refreshProbeCores(force);
    if (Array.isArray(detected) && detected.length === 0) {
      if (probePreset.value === 'standard' || probePreset.value === 'speed') {
        updateNodeProbeConfig({ preset: 'tcping' });
      }
    }
    return detected;
  }

  function ensureProbeCoresLoaded(): Promise<string[] | null> {
    return refreshProbeCores(false);
  }

  function setAgentProbeMode(mode: string): void {
    updateNodeProbeConfig({ preset: mode === 'speed' ? 'speed' : 'standard' });
  }

  function updateAgentProbeSettings(patch: Partial<AgentProbeSettings>): void {
    updateNodeProbeConfig(patch);
  }

  return {
    nodeProbeConfig,
    probePreset,
    setProbePreset,
    pingMode,
    setPingMode,
    agentProbeMode,
    setAgentProbeMode,
    agentProbeSettings,
    updateAgentProbeSettings,
    updateNodeProbeConfig,
    availableProbeCores,
    isLoadingProbeCores,
    refreshProbeCores,
    ensureProbeCoresLoaded,
  };
}

export async function executeInspectBatch(
  targets: Array<{ id: string; url: string }>,
  options: {
    forceRefresh?: boolean;
    persist?: boolean;
    signal?: AbortSignal;
    chunkSize?: number;
    onChunk?: (chunkNetworks: Record<string, NodeNetworkRuntime>, chunkCount: number) => void;
  } = {},
): Promise<{ networks: Record<string, NodeNetworkRuntime>; resolvedCount: number }> {
  const chunkSize = Math.max(1, Math.min(100, options.chunkSize ?? 100));
  const networks: Record<string, NodeNetworkRuntime> = {};
  let resolvedCount = 0;

  for (let i = 0; i < targets.length; i += chunkSize) {
    if (options.signal?.aborted) break;
    const chunk = targets.slice(i, i + chunkSize);
    const resp = (await api.post(
      API_ENDPOINTS.NODES_INSPECT,
      {
        nodes: chunk,
        forceRefresh: Boolean(options.forceRefresh),
        persist: options.persist ?? true,
      },
      options.signal ? { signal: options.signal } : {},
    )) as { results?: Record<string, NodeInspectInfo> } | null;
    if (options.signal?.aborted) break;

    const chunkResults = resp?.results || {};
    const chunkNetworks: Record<string, NodeNetworkRuntime> = {};
    for (const item of chunk) {
      const info = chunkResults[item.id];
      if (info) {
        const { id: _id, __url: _url, ...cleanInfo } = info;
        const network = cleanInfo as NodeNetworkRuntime;
        networks[item.id] = network;
        chunkNetworks[item.id] = network;
        if (typeof info.ip === 'string' && info.ip.trim() !== '') {
          resolvedCount += 1;
        }
      }
    }
    options.onChunk?.(chunkNetworks, chunk.length);
  }

  return { networks, resolvedCount };
}

export interface AgentProbeTargetInput {
  id: string;
  name: string;
  url: string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
}

export async function executeAgentProbeChunk(
  targets: AgentProbeTargetInput[],
  options: {
    mode: AgentProbeMode;
    settings: AgentProbeSettings;
    refreshEntry?: boolean;
    includeEntry?: boolean;
    persist?: boolean;
    signal?: AbortSignal;
  },
): Promise<{
  probes: Record<string, NodeProbeRuntime>;
  networks: Record<string, NodeNetworkRuntime>;
  testedAt: string;
}> {
  const res = await request<{
    success: boolean;
    probeCore?: string;
    results?: AgentProbeApiItem[];
    probes?: Record<string, NodeProbeRuntime>;
    networks?: Record<string, NodeNetworkRuntime>;
    testedAt?: string;
    error?: string;
  }>(API_ENDPOINTS.AGENT_PROBE, {
    method: 'POST',
    ...(options.signal ? { signal: options.signal } : {}),
    body: JSON.stringify({
      targets,
      mode: options.mode,
      ...(options.settings.engine && options.settings.engine !== 'auto' ? { engine: options.settings.engine } : {}),
      testUrl: options.settings.testUrl,
      ...(options.refreshEntry ? { refreshEntry: true } : {}),
      ...(options.includeEntry ? { includeEntry: true } : {}),
      ...(options.persist === false ? { persist: false } : {}),
      ...(options.mode === 'speed'
        ? {
            downloadUrl: options.settings.downloadUrl,
            concurrency: options.settings.speedConcurrency,
            speedTimeoutMs: options.settings.speedTimeoutSec * 1000,
            timeoutMs: 8000,
          }
        : { timeoutMs: 5000 }),
    }),
  });

  if (!res.success || !Array.isArray(res.results)) {
    throw new Error(res.error || t('manualNodes.pingAgentFailed'));
  }

  const testedAt = res.testedAt || new Date().toISOString();
  const probes: Record<string, NodeProbeRuntime> = {};
  const networks: Record<string, NodeNetworkRuntime> = {};

  for (let i = 0; i < targets.length; i++) {
    const target = targets[i];
    const matched = res.results.find((r) => r.id && r.id === target.id) || res.results[i];
    probes[target.id] = res.probes?.[target.id] || normalizeAgentProbeToRuntime(matched, res.probeCore, testedAt);
    const network = res.networks?.[target.id];
    if (network) {
      networks[target.id] = network;
    }
  }

  return { probes, networks, testedAt };
}

export interface AgentProbeBatchOptions {
  mode: AgentProbeMode;
  settings: AgentProbeSettings;
  refreshEntry?: boolean;
  includeEntry?: boolean | ((chunk: AgentProbeTargetInput[]) => boolean);
  persist?: boolean;
  signal?: AbortSignal;
  chunkSize?: number;
  onChunk?: (
    chunk: AgentProbeTargetInput[],
    result: {
      probes: Record<string, NodeProbeRuntime>;
      networks: Record<string, NodeNetworkRuntime>;
      testedAt: string;
    },
  ) => void;
  onAborted?: (remaining: AgentProbeTargetInput[]) => void;
  onError?: (remaining: AgentProbeTargetInput[], errorMessage: string) => void;
}

export async function executeAgentProbeBatch(
  targets: AgentProbeTargetInput[],
  options: AgentProbeBatchOptions,
): Promise<{ okCount: number; testedCount: number; aborted: boolean; error?: string }> {
  const chunkSize =
    options.chunkSize ??
    (options.mode === 'speed' ? Math.min(10, Math.max(options.settings.speedConcurrency * 2, 2)) : 20);
  let okCount = 0;
  let testedCount = 0;

  for (let i = 0; i < targets.length; i += chunkSize) {
    if (options.signal?.aborted) {
      options.onAborted?.(targets.slice(i));
      return { okCount, testedCount, aborted: true };
    }
    const chunk = targets.slice(i, i + chunkSize);
    const includeEntry =
      typeof options.includeEntry === 'function' ? options.includeEntry(chunk) : options.includeEntry;
    try {
      const result = await executeAgentProbeChunk(chunk, {
        mode: options.mode,
        settings: options.settings,
        refreshEntry: options.refreshEntry,
        includeEntry,
        persist: options.persist,
        signal: options.signal,
      });
      if (options.signal?.aborted) {
        options.onAborted?.(targets.slice(i));
        return { okCount, testedCount, aborted: true };
      }
      for (const item of chunk) {
        if (result.probes[item.id]?.status === 'ok') {
          okCount += 1;
        }
        testedCount += 1;
      }
      options.onChunk?.(chunk, result);
    } catch (err: unknown) {
      if (options.signal?.aborted || isAbortError(err)) {
        options.onAborted?.(targets.slice(i));
        return { okCount, testedCount, aborted: true };
      }
      const errorMessage = extractErrorMessage(err, t('manualNodes.pingAgentFailed'));
      options.onError?.(targets.slice(i), errorMessage);
      return { okCount, testedCount, aborted: false, error: errorMessage };
    }
  }

  return { okCount, testedCount, aborted: false };
}

export interface TcpingBatchTarget {
  id: string;
  host: string;
  port: number | string;
  url?: string;
}

export interface TcpingBatchOptions<T extends TcpingBatchTarget> {
  timeoutMs?: number;
  persist?: boolean;
  includeEntry?: boolean | ((chunk: T[]) => boolean);
  refreshEntry?: boolean;
  chunkSize?: number;
  signal?: AbortSignal;
  onChunk?: (
    chunk: T[],
    result: {
      results: Record<string, TcpingEntry>;
      networks?: Record<string, NodeNetworkRuntime>;
      testedAt?: string;
    },
  ) => void;
  onAborted?: (remaining: T[]) => void;
  onChunkError?: (chunk: T[], error: unknown) => void;
}

export async function executeTcpingBatch<T extends TcpingBatchTarget>(
  targets: T[],
  options: TcpingBatchOptions<T> = {},
): Promise<{ aborted: boolean }> {
  const chunkSize = Math.max(1, options.chunkSize ?? 20);
  const timeoutMs = options.timeoutMs ?? 3000;
  const persist = options.persist ?? true;

  for (let i = 0; i < targets.length; i += chunkSize) {
    if (options.signal?.aborted) {
      options.onAborted?.(targets.slice(i));
      return { aborted: true };
    }
    const chunk = targets.slice(i, i + chunkSize);
    const includeEntry =
      typeof options.includeEntry === 'function' ? options.includeEntry(chunk) : options.includeEntry;
    try {
      const result = await tcpingNodes(
        chunk.map((item) => ({
          id: item.id,
          host: item.host,
          port: item.port,
          ...(item.url ? { url: item.url } : {}),
        })),
        timeoutMs,
        persist,
        {
          signal: options.signal,
          includeEntry,
          refreshEntry: options.refreshEntry,
        },
      );
      if (options.signal?.aborted) {
        options.onAborted?.(targets.slice(i));
        return { aborted: true };
      }
      options.onChunk?.(chunk, result);
    } catch (err: unknown) {
      if (options.signal?.aborted || isAbortError(err)) {
        options.onAborted?.(targets.slice(i));
        return { aborted: true };
      }
      options.onChunkError?.(chunk, err);
    }
  }

  return { aborted: false };
}
