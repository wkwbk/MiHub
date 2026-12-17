import { ref } from 'vue';
import { storeToRefs } from 'pinia';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { isRecord } from '@/core/utils/guards.js';
import type { NodeNetworkRuntime, NodeProbeRuntime } from '@/core/types.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { api, request } from '@/lib/http.js';
import { type TcpingEntry } from '@/utils/ping.js';
import { readPreference, readRawPreference, writePreference, writeRawPreference } from '@/utils/local-preference.js';
import { t } from '@/i18n/index.js';

export type PingMode = 'tcping' | 'agent';
export type AgentProbeMode = 'latency' | 'geo' | 'speed';
export type NodeProbePreset = 'inspect' | 'tcping' | 'standard' | 'speed';

export function isNodeProbePreset(val: string | null | undefined): val is NodeProbePreset {
  return val === 'inspect' || val === 'tcping' || val === 'standard' || val === 'speed';
}

export interface AgentProbeSettings {
  testUrl: string;
  downloadUrl: string;
  speedConcurrency: number;
  speedTimeoutSec: number;
}

export const DEFAULT_AGENT_PROBE_SETTINGS: AgentProbeSettings = {
  testUrl: DEFAULT_PROBE_URL,
  downloadUrl: 'https://speed.cloudflare.com/__down?bytes=25000000',
  speedConcurrency: 2,
  speedTimeoutSec: 10,
};

export function normalizeAgentProbeSettings(raw?: Partial<AgentProbeSettings> | null): AgentProbeSettings {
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
  return { testUrl, downloadUrl, speedConcurrency, speedTimeoutSec };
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
  error?: string;
}

export function isAbortError(error: unknown): boolean {
  return (
    (error instanceof Error && error.name === 'AbortError') ||
    (typeof error === 'object' && error !== null && (error as { name?: unknown }).name === 'AbortError')
  );
}

export function normalizeTcpingToRuntime(entry: TcpingEntry | undefined, fallbackTestedAt?: string): NodeProbeRuntime {
  if (!entry) {
    return { status: 'error', latency: -1, mode: 'tcping' };
  }
  const status: NodeProbeRuntime['status'] =
    entry.status === 'ok' || entry.status === 'timeout' || entry.status === 'error' || entry.status === 'unsupported'
      ? entry.status
      : 'error';
  const testedAt = typeof entry.testedAt === 'string' && entry.testedAt ? entry.testedAt : fallbackTestedAt;
  return {
    status,
    latency: typeof entry.latency === 'number' ? entry.latency : -1,
    mode: 'tcping',
    ...(typeof entry.message === 'string' && entry.message ? { message: entry.message } : {}),
    ...(testedAt ? { testedAt } : {}),
  };
}

export function normalizeAgentProbeToRuntime(
  item: AgentProbeApiItem | undefined,
  fallbackCore?: string,
  testedAt?: string,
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
    ...(item.coreEngine || fallbackCore ? { coreEngine: item.coreEngine || fallbackCore } : {}),
    ...(item.probeMode ? { probeMode: item.probeMode } : {}),
    ...(testedAt ? { testedAt } : {}),
  };
}

const PING_MODE_PREF_KEY = 'mihub_manual_nodes_ping_mode';
const AGENT_PROBE_MODE_PREF_KEY = 'mihub_manual_nodes_agent_probe_mode';
const AGENT_PROBE_SETTINGS_PREF_KEY = 'mihub_manual_nodes_agent_probe_settings';
const PROBE_PRESET_PREF_KEY = 'mihub_manual_nodes_probe_preset';

export function useProbePreferences() {
  const agentStore = useAgentStore();
  const { showToast } = useToastStore();
  const { availableProbeCores, isLoadingProbeCores } = storeToRefs(agentStore);

  const rawPresetPref = readRawPreference(PROBE_PRESET_PREF_KEY);
  const rawPingPref = readRawPreference(PING_MODE_PREF_KEY);
  const pingMode = ref<PingMode>(rawPingPref === 'agent' ? 'agent' : 'tcping');
  const rawAgentPref = readRawPreference(AGENT_PROBE_MODE_PREF_KEY);
  const agentProbeMode = ref<AgentProbeMode>(
    rawAgentPref === 'latency' || rawAgentPref === 'speed' ? rawAgentPref : 'geo',
  );
  const probePreset = ref<NodeProbePreset>(
    isNodeProbePreset(rawPresetPref)
      ? rawPresetPref
      : pingMode.value === 'agent'
        ? agentProbeMode.value === 'speed'
          ? 'speed'
          : 'standard'
        : 'tcping',
  );
  const refreshEntryDns = ref(false);
  const agentProbeSettings = ref<AgentProbeSettings>(
    readPreference<AgentProbeSettings>(
      AGENT_PROBE_SETTINGS_PREF_KEY,
      (val) => (isRecord(val) ? normalizeAgentProbeSettings(val as Partial<AgentProbeSettings>) : undefined),
      { ...DEFAULT_AGENT_PROBE_SETTINGS },
    ),
  );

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
    probePreset.value = next;
    writeRawPreference(PROBE_PRESET_PREF_KEY, next);
    if (next === 'standard') {
      pingMode.value = 'agent';
      writeRawPreference(PING_MODE_PREF_KEY, 'agent');
      agentProbeMode.value = 'geo';
      writeRawPreference(AGENT_PROBE_MODE_PREF_KEY, 'geo');
    } else if (next === 'speed') {
      pingMode.value = 'agent';
      writeRawPreference(PING_MODE_PREF_KEY, 'agent');
      agentProbeMode.value = 'speed';
      writeRawPreference(AGENT_PROBE_MODE_PREF_KEY, 'speed');
    } else if (next === 'tcping') {
      pingMode.value = 'tcping';
      writeRawPreference(PING_MODE_PREF_KEY, 'tcping');
    }
  }

  function setPingMode(mode: string): void {
    const next: PingMode = mode === 'agent' ? 'agent' : 'tcping';
    if (next === 'agent' && availableProbeCores.value !== null && availableProbeCores.value.length === 0) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }
    pingMode.value = next;
    writeRawPreference(PING_MODE_PREF_KEY, next);
    probePreset.value = next === 'agent' ? (agentProbeMode.value === 'speed' ? 'speed' : 'standard') : 'tcping';
    writeRawPreference(PROBE_PRESET_PREF_KEY, probePreset.value);
  }

  async function refreshProbeCores(force = true): Promise<string[] | null> {
    const detected = await agentStore.refreshProbeCores(force);
    if (Array.isArray(detected) && detected.length === 0) {
      if (pingMode.value === 'agent' || probePreset.value === 'standard' || probePreset.value === 'speed') {
        setPingMode('tcping');
      }
    } else if (Array.isArray(detected) && detected.length > 0) {
      const hasSavedPreset = isNodeProbePreset(readRawPreference(PROBE_PRESET_PREF_KEY));
      const hasSavedPing = readRawPreference(PING_MODE_PREF_KEY) !== null;
      if (!hasSavedPreset && !hasSavedPing) {
        probePreset.value = 'standard';
        pingMode.value = 'agent';
        agentProbeMode.value = 'geo';
      }
    }
    return detected;
  }

  function ensureProbeCoresLoaded(): Promise<string[] | null> {
    return refreshProbeCores(false);
  }

  function setAgentProbeMode(mode: string): void {
    const next: AgentProbeMode = mode === 'latency' ? 'latency' : mode === 'speed' ? 'speed' : 'geo';
    agentProbeMode.value = next;
    writeRawPreference(AGENT_PROBE_MODE_PREF_KEY, next);
    if (pingMode.value === 'agent') {
      probePreset.value = next === 'speed' ? 'speed' : 'standard';
      writeRawPreference(PROBE_PRESET_PREF_KEY, probePreset.value);
    }
  }

  function updateAgentProbeSettings(patch: Partial<AgentProbeSettings>): void {
    const next = normalizeAgentProbeSettings({ ...agentProbeSettings.value, ...patch });
    agentProbeSettings.value = next;
    writePreference(AGENT_PROBE_SETTINGS_PREF_KEY, next);
  }

  return {
    probePreset,
    setProbePreset,
    refreshEntryDns,
    pingMode,
    setPingMode,
    agentProbeMode,
    setAgentProbeMode,
    agentProbeSettings,
    updateAgentProbeSettings,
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

export async function executeAgentProbeChunk(
  targets: Array<{ id: string; name: string; url: string }>,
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
