import { ref, type ComputedRef, type Ref } from 'vue';
import type { NodeIR, ParsedNodeInfo } from '@/core/types.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import {
  executeAgentProbeChunk,
  executeInspectBatch,
  isAbortError,
  type AgentProbeSettings,
  type NodeProbePreset,
  type PingResult,
} from '@/composables/useNodeProbe.js';
import { isUdpOnlyProtocol } from '@/core/protocols/constants.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { tcpingNodes } from '@/utils/ping.js';

export interface PreviewNodeItem {
  url: string;
  name?: string;
  protocol?: string;
  region?: string;
  server?: string;
  port?: number | string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
  dialerProxy?: string;
  enabled?: boolean;
  ir?: NodeIR;

  [key: string]: unknown;
}

export function getPreviewNodeKey(node: PreviewNodeItem | null | undefined): string {
  if (!node) return '';
  return String(node.url || '').trim() || String(node.name || '').trim();
}

export function isPreviewNodeUdpOnly(node: PreviewNodeItem): boolean {
  if (node.url) return isUdpOnlyProtocol(node.url);
  const proto = String(node.protocol || '').trim().toLowerCase();
  return proto ? isUdpOnlyProtocol(`${proto}://`) : false;
}

function toPingState(
  probe: {
    status: string;
    latency: number;
    mode: string;
    message?: string;
    speedMbps?: number;
    speedError?: string;
    probeMode?: string;
    coreEngine?: string;
  },
  network?: NodeInspectInfo,
): PingResult {
  const rawStatus = probe.status;
  const status: PingResult['status'] =
    rawStatus === 'ok' || rawStatus === 'timeout' || rawStatus === 'unsupported' || rawStatus === 'loading'
      ? rawStatus
      : 'error';
  return {
    status,
    latency: probe.latency,
    mode: probe.mode === 'agent' ? 'agent' : 'tcping',
    ...(probe.message ? { message: probe.message } : {}),
    ...(typeof probe.speedMbps === 'number' && probe.speedMbps > 0 ? { speedMbps: probe.speedMbps } : {}),
    ...(probe.speedError ? { speedError: probe.speedError } : {}),
    ...(probe.probeMode ? { probeMode: probe.probeMode as PingResult['probeMode'] } : {}),
    ...(probe.coreEngine ? { coreEngine: probe.coreEngine } : {}),
    ...(network?.exitCountryCode ? { country: network.exitCountryCode } : {}),
    ...(network?.exitIp ? { exitIp: network.exitIp } : {}),
    testedAt: new Date().toISOString(),
  };
}

function toTcpingState(entry?: { status?: string; latency?: number; message?: string; testedAt?: string }): PingResult {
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
    testedAt: entry?.testedAt || new Date().toISOString(),
  };
}

export interface UseNodePreviewProbeOptions {
  allowPing: ComputedRef<boolean>;
  canManageSubscriptionNodes: ComputedRef<boolean>;
  filteredNodes: ComputedRef<PreviewNodeItem[]>;
  probePreset: Ref<NodeProbePreset>;
  agentProbeSettings: ComputedRef<AgentProbeSettings>;
  isAgentUnavailable: ComputedRef<boolean>;
  parseNodeInfo: (node: PreviewNodeItem) => Partial<ParsedNodeInfo>;
  setBatchNodesEnabled: (urls: string[], enabled: boolean) => void;
  t: (key: string, params?: Record<string, unknown>) => string;
  showToast: (message: string, type?: 'info' | 'success' | 'warning' | 'error') => void;
}

export function useNodePreviewProbe(opts: UseNodePreviewProbeOptions) {
  const nodePingMap = ref<Record<string, PingResult>>({});
  const nodeInspectMap = ref<Record<string, NodeInspectInfo>>({});
  const isTestingLatency = ref(false);
  const probeProgress = ref({ done: 0, total: 0 });
  const autoDisableFailed = ref(false);
  let probeController: AbortController | null = null;

  const stopTesting = () => {
    probeController?.abort();
  };

  const resetProbeState = () => {
    probeController?.abort();
    probeController = null;
    nodePingMap.value = {};
    nodeInspectMap.value = {};
    probeProgress.value = { done: 0, total: 0 };
    isTestingLatency.value = false;
  };

  const clearLoadingPingStates = (urls: string[]) => {
    const next = { ...nodePingMap.value };
    let changed = false;
    for (const url of urls) {
      if (next[url]?.status === 'loading') {
        delete next[url];
        changed = true;
      }
    }
    if (changed) {
      nodePingMap.value = next;
    }
  };

  const testSingleNode = async (node: PreviewNodeItem, presetOverride?: NodeProbePreset) => {
    const key = getPreviewNodeKey(node);
    if (!key || !opts.allowPing.value) return;
    const preset = presetOverride ?? opts.probePreset.value;

    if (preset === 'inspect') {
      if (!node.url) return;
      try {
        const { networks } = await executeInspectBatch([{ id: key, url: node.url }], {
          forceRefresh: true,
          persist: false,
        });
        if (networks[key]) {
          nodeInspectMap.value = {
            ...nodeInspectMap.value,
            [key]: networks[key] as NodeInspectInfo,
          };
        }
      } catch (err: unknown) {
        opts.showToast(extractErrorMessage(err, opts.t('manualNodes.inspectFailed')), 'error');
      }
      return;
    }

    if (preset === 'standard' || preset === 'speed') {
      const hasRaw = Boolean(node.rawFormat && node.rawConfig && typeof node.rawConfig === 'object');
      if (!node.url && !hasRaw) {
        nodePingMap.value = {
          ...nodePingMap.value,
          [key]: { status: 'unsupported', latency: -1, mode: 'agent', testedAt: new Date().toISOString() },
        };
        return;
      }
      if (opts.isAgentUnavailable.value) {
        opts.showToast(opts.t('manualNodes.pingAgentCoreMissing'), 'warning');
        return;
      }
      nodePingMap.value = {
        ...nodePingMap.value,
        [key]: { status: 'loading', latency: 0, mode: 'agent' },
      };
      let result: PingResult;
      try {
        const { probes, networks } = await executeAgentProbeChunk(
          [
            {
              id: key,
              name: String(node.name || ''),
              url: node.url || '',
              ...(hasRaw ? { rawFormat: node.rawFormat, rawConfig: node.rawConfig } : {}),
            },
          ],
          {
            mode: preset === 'speed' ? 'speed' : 'geo',
            settings: opts.agentProbeSettings.value,
            includeEntry: Boolean(node.url),
            persist: false,
          },
        );
        const net = networks[key] as NodeInspectInfo | undefined;
        if (net) {
          nodeInspectMap.value = { ...nodeInspectMap.value, [key]: net };
        }
        const probe = probes[key];
        result = probe
          ? toPingState(probe, net)
          : { status: 'error', latency: -1, mode: 'agent', testedAt: new Date().toISOString() };
      } catch (err: unknown) {
        const msg = extractErrorMessage(err, opts.t('manualNodes.pingAgentFailed'));
        opts.showToast(msg, 'warning');
        result = { status: 'error', latency: -1, mode: 'agent', message: msg, testedAt: new Date().toISOString() };
      }

      nodePingMap.value = {
        ...nodePingMap.value,
        [key]: result,
      };

      if (
        autoDisableFailed.value &&
        opts.canManageSubscriptionNodes.value &&
        (result.status === 'timeout' || result.status === 'error')
      ) {
        opts.setBatchNodesEnabled([key], false);
      }
      return;
    }

    // L2: TCPing (+ concurrent entry IP backfill)
    if (isPreviewNodeUdpOnly(node)) {
      nodePingMap.value = {
        ...nodePingMap.value,
        [key]: { status: 'unsupported', latency: -1, mode: 'tcping' },
      };
      return;
    }
    const info = opts.parseNodeInfo(node);
    const host = String(info.server || '').trim();
    const port = Number(info.port) || 0;
    if (!host || !port) {
      nodePingMap.value = {
        ...nodePingMap.value,
        [key]: { status: 'error', latency: -1, mode: 'tcping' },
      };
      return;
    }

    nodePingMap.value = {
      ...nodePingMap.value,
      [key]: { status: 'loading', latency: 0, mode: 'tcping' },
    };

    let result: PingResult;
    try {
      const { results, networks, testedAt } = await tcpingNodes(
        [{ id: key, host, port, ...(node.url ? { url: node.url } : {}) }],
        3000,
        false,
        { includeEntry: Boolean(node.url) },
      );
      if (networks?.[key]) {
        nodeInspectMap.value = {
          ...nodeInspectMap.value,
          [key]: networks[key] as NodeInspectInfo,
        };
      }
      const entry = results[key];
      result = toTcpingState(entry ? { ...entry, testedAt: entry.testedAt || testedAt } : undefined);
    } catch {
      result = toTcpingState();
    }

    nodePingMap.value = {
      ...nodePingMap.value,
      [key]: result,
    };

    if (
      autoDisableFailed.value &&
      opts.canManageSubscriptionNodes.value &&
      !isPreviewNodeUdpOnly(node) &&
      (result.status === 'timeout' || result.status === 'error')
    ) {
      opts.setBatchNodesEnabled([key], false);
    }
  };

  const testFilteredNodes = async () => {
    if (isTestingLatency.value || !opts.allowPing.value || opts.filteredNodes.value.length === 0) return;
    const preset = opts.probePreset.value;
    if ((preset === 'standard' || preset === 'speed') && opts.isAgentUnavailable.value) {
      opts.showToast(opts.t('manualNodes.pingAgentCoreMissing'), 'warning');
      return;
    }

    isTestingLatency.value = true;
    probeController?.abort();
    const controller = new AbortController();
    probeController = controller;
    const candidates =
      preset === 'inspect'
        ? opts.filteredNodes.value.filter((n) => Boolean(n?.url))
        : preset === 'tcping'
          ? opts.filteredNodes.value.filter((n) => Boolean(getPreviewNodeKey(n)))
          : opts.filteredNodes.value.filter((n) =>
              Boolean(n?.url || (n?.rawFormat && n?.rawConfig && typeof n.rawConfig === 'object')),
            );
    probeProgress.value = { done: 0, total: candidates.length };
    if (candidates.length === 0) {
      isTestingLatency.value = false;
      probeController = null;
      return;
    }

    try {
      if (preset === 'inspect') {
        const targets = candidates.map((n) => ({ id: getPreviewNodeKey(n), url: n.url }));
        const { resolvedCount } = await executeInspectBatch(targets, {
          forceRefresh: true,
          persist: false,
          signal: controller.signal,
          chunkSize: 50,
          onChunk: (chunkNetworks, chunkCount) => {
            nodeInspectMap.value = {
              ...nodeInspectMap.value,
              ...(chunkNetworks as Record<string, NodeInspectInfo>),
            };
            probeProgress.value = {
              done: Math.min(targets.length, probeProgress.value.done + chunkCount),
              total: targets.length,
            };
          },
        });
        if (!controller.signal.aborted) {
          if (resolvedCount === 0) {
            opts.showToast(opts.t('manualNodes.inspectFailed'), 'error');
          } else if (resolvedCount < targets.length) {
            opts.showToast(
              opts.t('manualNodes.inspectPartial', { resolved: resolvedCount, total: targets.length }),
              'warning',
            );
          } else {
            opts.showToast(opts.t('manualNodes.inspectCompleted', { count: resolvedCount }), 'success');
          }
        }
        return;
      }

      if (preset === 'standard' || preset === 'speed') {
        const loadingUpdates: Record<string, PingResult> = {};
        candidates.forEach((n) => {
          loadingUpdates[getPreviewNodeKey(n)] = { status: 'loading', latency: 0, mode: 'agent' };
        });
        nodePingMap.value = { ...nodePingMap.value, ...loadingUpdates };

        const chunkSize =
          preset === 'speed' ? Math.min(10, Math.max(opts.agentProbeSettings.value.speedConcurrency * 2, 2)) : 20;
        const agentMode = preset === 'speed' ? 'speed' : 'geo';
        let okCount = 0;

        for (let i = 0; i < candidates.length; i += chunkSize) {
          if (controller.signal.aborted) {
            clearLoadingPingStates(candidates.slice(i).map((n) => getPreviewNodeKey(n)));
            return;
          }
          const chunk = candidates.slice(i, i + chunkSize);
          const targets = chunk.map((n) => {
            const hasRaw = Boolean(n.rawFormat && n.rawConfig && typeof n.rawConfig === 'object');
            return {
              id: getPreviewNodeKey(n),
              name: String(n.name || ''),
              url: n.url || '',
              ...(hasRaw ? { rawFormat: n.rawFormat, rawConfig: n.rawConfig } : {}),
            };
          });
          try {
            const { probes, networks } = await executeAgentProbeChunk(targets, {
              mode: agentMode,
              settings: opts.agentProbeSettings.value,
              includeEntry: chunk.some((item) => Boolean(item.url)),
              persist: false,
              signal: controller.signal,
            });
            if (controller.signal.aborted) {
              clearLoadingPingStates(candidates.slice(i).map((n) => getPreviewNodeKey(n)));
              return;
            }
            if (Object.keys(networks).length > 0) {
              nodeInspectMap.value = {
                ...nodeInspectMap.value,
                ...(networks as Record<string, NodeInspectInfo>),
              };
            }
            const nextPing: Record<string, PingResult> = {};
            for (const item of chunk) {
              const key = getPreviewNodeKey(item);
              const probe = probes[key];
              const net = networks[key] as NodeInspectInfo | undefined;
              nextPing[key] = probe
                ? toPingState(probe, net)
                : { status: 'error', latency: -1, mode: 'agent', testedAt: new Date().toISOString() };
              if (nextPing[key].status === 'ok') okCount += 1;
            }
            nodePingMap.value = { ...nodePingMap.value, ...nextPing };
          } catch (err: unknown) {
            if (controller.signal.aborted || isAbortError(err)) {
              clearLoadingPingStates(candidates.slice(i).map((n) => getPreviewNodeKey(n)));
              return;
            }
            const msg = extractErrorMessage(err, opts.t('manualNodes.pingAgentFailed'));
            const failUpdates: Record<string, PingResult> = {};
            const now = new Date().toISOString();
            for (let j = i; j < candidates.length; j++) {
              failUpdates[getPreviewNodeKey(candidates[j])] = {
                status: 'error',
                latency: -1,
                mode: 'agent',
                message: msg,
                testedAt: now,
              };
            }
            nodePingMap.value = { ...nodePingMap.value, ...failUpdates };
            opts.showToast(msg, 'error');
            return;
          }
          probeProgress.value = {
            done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
            total: candidates.length,
          };
        }

        if (!controller.signal.aborted) {
          if (autoDisableFailed.value && opts.canManageSubscriptionNodes.value) {
            const toDisable = candidates
              .filter((node) => {
                const ping = nodePingMap.value[getPreviewNodeKey(node)];
                return ping && (ping.status === 'timeout' || ping.status === 'error');
              })
              .map((node) => getPreviewNodeKey(node));
            if (toDisable.length > 0) {
              opts.setBatchNodesEnabled(toDisable, false);
              opts.showToast(opts.t('nodePreview.autoDisabledFailedCount', { count: toDisable.length }), 'info');
            }
          }
          opts.showToast(opts.t('manualNodes.pingAgentCompleted', { ok: okCount, total: candidates.length }), 'success');
        }
        return;
      }

      // L2: TCPing (+ concurrent entry IP backfill)
      const udpNodes: PreviewNodeItem[] = [];
      const testable: Array<{ node: PreviewNodeItem; key: string; host: string; port: number }> = [];

      for (const node of candidates) {
        const key = getPreviewNodeKey(node);
        if (isPreviewNodeUdpOnly(node)) {
          udpNodes.push(node);
        } else {
          const info = opts.parseNodeInfo(node);
          const host = String(info.server || '').trim();
          const port = Number(info.port) || 0;
          if (host && port) {
            testable.push({ node, key, host, port });
          } else {
            nodePingMap.value = {
              ...nodePingMap.value,
              [key]: toTcpingState(),
            };
          }
        }
      }

      if (udpNodes.length > 0) {
        const udpUpdates: Record<string, PingResult> = {};
        const now = new Date().toISOString();
        udpNodes.forEach((n) => {
          udpUpdates[getPreviewNodeKey(n)] = { status: 'unsupported', latency: -1, mode: 'tcping', testedAt: now };
        });
        nodePingMap.value = { ...nodePingMap.value, ...udpUpdates };
      }
      probeProgress.value = {
        done: candidates.length - testable.length,
        total: candidates.length,
      };

      if (testable.length > 0) {
        const loadingUpdates: Record<string, PingResult> = {};
        testable.forEach(({ key }) => {
          loadingUpdates[key] = { status: 'loading', latency: 0, mode: 'tcping' };
        });
        nodePingMap.value = { ...nodePingMap.value, ...loadingUpdates };

        const CHUNK_SIZE = 15;
        for (let i = 0; i < testable.length; i += CHUNK_SIZE) {
          if (controller.signal.aborted) {
            clearLoadingPingStates(testable.slice(i).map((item) => item.key));
            return;
          }
          const chunk = testable.slice(i, i + CHUNK_SIZE);
          try {
            const { results, networks, testedAt } = await tcpingNodes(
              chunk.map((item) => ({
                id: item.key,
                host: item.host,
                port: item.port,
                ...(item.node.url ? { url: item.node.url } : {}),
              })),
              3000,
              false,
              { signal: controller.signal, includeEntry: chunk.some((item) => Boolean(item.node.url)) },
            );
            if (controller.signal.aborted) {
              clearLoadingPingStates(testable.slice(i).map((item) => item.key));
              return;
            }
            if (networks && Object.keys(networks).length > 0) {
              nodeInspectMap.value = {
                ...nodeInspectMap.value,
                ...(networks as Record<string, NodeInspectInfo>),
              };
            }
            const nextResults: Record<string, PingResult> = {};
            chunk.forEach(({ key }) => {
              const entry = results[key];
              nextResults[key] = toTcpingState(entry ? { ...entry, testedAt: entry.testedAt || testedAt } : undefined);
            });
            nodePingMap.value = { ...nodePingMap.value, ...nextResults };
          } catch (err: unknown) {
            if (controller.signal.aborted || isAbortError(err)) {
              clearLoadingPingStates(testable.slice(i).map((item) => item.key));
              return;
            }
            const nextResults: Record<string, PingResult> = {};
            chunk.forEach(({ key }) => {
              nextResults[key] = toTcpingState();
            });
            nodePingMap.value = { ...nodePingMap.value, ...nextResults };
          }
          probeProgress.value = {
            done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
            total: candidates.length,
          };
        }
      }

      if (!controller.signal.aborted && autoDisableFailed.value && opts.canManageSubscriptionNodes.value) {
        const toDisable = testable
          .filter(({ key }) => {
            const ping = nodePingMap.value[key];
            return ping && (ping.status === 'timeout' || ping.status === 'error');
          })
          .map(({ key }) => key);
        if (toDisable.length > 0) {
          opts.setBatchNodesEnabled(toDisable, false);
          opts.showToast(opts.t('nodePreview.autoDisabledFailedCount', { count: toDisable.length }), 'info');
        }
      }
    } catch (err: unknown) {
      if (!controller.signal.aborted && !isAbortError(err)) {
        opts.showToast(extractErrorMessage(err, opts.t('manualNodes.pingAgentFailed')), 'error');
      }
    } finally {
      if (probeController === controller) {
        probeController = null;
      }
      isTestingLatency.value = false;
    }
  };

  return {
    nodePingMap,
    nodeInspectMap,
    isTestingLatency,
    probeProgress,
    autoDisableFailed,
    stopTesting,
    resetProbeState,
    testSingleNode,
    testFilteredNodes,
  };
}
