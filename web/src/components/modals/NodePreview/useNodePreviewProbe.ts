import { ref, type ComputedRef, type Ref } from 'vue';
import type { NodeIR, ParsedNodeInfo } from '@/core/types.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import {
  executeAgentProbeBatch,
  executeAgentProbeChunk,
  executeInspectBatch,
  executeTcpingBatch,
  isAbortError,
  probeRuntimeToPingResult,
  tcpingEntryToPingResult,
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
  const proto = String(node.protocol || '')
    .trim()
    .toLowerCase();
  return proto ? isUdpOnlyProtocol(`${proto}://`) : false;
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
          ? { ...probeRuntimeToPingResult(probe, net), testedAt: probe.testedAt || new Date().toISOString() }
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
      result = tcpingEntryToPingResult(entry ? { ...entry, testedAt: entry.testedAt || testedAt } : undefined);
    } catch {
      result = tcpingEntryToPingResult();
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
        const targets = candidates.map((n) => {
          const key = getPreviewNodeKey(n);
          loadingUpdates[key] = { status: 'loading', latency: 0, mode: 'agent' };
          const hasRaw = Boolean(n.rawFormat && n.rawConfig && typeof n.rawConfig === 'object');
          return {
            id: key,
            name: String(n.name || ''),
            url: n.url || '',
            ...(hasRaw ? { rawFormat: n.rawFormat, rawConfig: n.rawConfig } : {}),
          };
        });
        nodePingMap.value = { ...nodePingMap.value, ...loadingUpdates };

        const batchOutcome = await executeAgentProbeBatch(targets, {
          mode: preset === 'speed' ? 'speed' : 'geo',
          settings: opts.agentProbeSettings.value,
          includeEntry: (chunk) => chunk.some((item) => Boolean(item.url)),
          persist: false,
          signal: controller.signal,
          onAborted: (remaining) => {
            clearLoadingPingStates(remaining.map((item) => item.id));
          },
          onChunk: (chunk, { probes, networks }) => {
            if (Object.keys(networks).length > 0) {
              nodeInspectMap.value = {
                ...nodeInspectMap.value,
                ...(networks as Record<string, NodeInspectInfo>),
              };
            }
            const nextPing: Record<string, PingResult> = {};
            const now = new Date().toISOString();
            for (const item of chunk) {
              const probe = probes[item.id];
              const net = networks[item.id] as NodeInspectInfo | undefined;
              nextPing[item.id] = probe
                ? { ...probeRuntimeToPingResult(probe, net), testedAt: probe.testedAt || now }
                : { status: 'error', latency: -1, mode: 'agent', testedAt: now };
            }
            nodePingMap.value = { ...nodePingMap.value, ...nextPing };
            probeProgress.value = {
              done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
              total: candidates.length,
            };
          },
          onError: (remaining, msg) => {
            const failUpdates: Record<string, PingResult> = {};
            const now = new Date().toISOString();
            for (const rem of remaining) {
              failUpdates[rem.id] = {
                status: 'error',
                latency: -1,
                mode: 'agent',
                message: msg,
                testedAt: now,
              };
            }
            nodePingMap.value = { ...nodePingMap.value, ...failUpdates };
            opts.showToast(msg, 'error');
          },
        });
        if (batchOutcome.aborted || batchOutcome.error) {
          return;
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
          opts.showToast(
            opts.t('manualNodes.pingAgentCompleted', { ok: batchOutcome.okCount, total: candidates.length }),
            'success',
          );
        }
        return;
      }

      // L2: TCPing (+ concurrent entry IP backfill)
      const udpNodes: PreviewNodeItem[] = [];
      const testable: Array<{
        node: PreviewNodeItem;
        id: string;
        key: string;
        host: string;
        port: number;
        url?: string;
      }> = [];

      for (const node of candidates) {
        const key = getPreviewNodeKey(node);
        if (isPreviewNodeUdpOnly(node)) {
          udpNodes.push(node);
        } else {
          const info = opts.parseNodeInfo(node);
          const host = String(info.server || '').trim();
          const port = Number(info.port) || 0;
          if (host && port) {
            testable.push({ node, id: key, key, host, port, ...(node.url ? { url: node.url } : {}) });
          } else {
            nodePingMap.value = {
              ...nodePingMap.value,
              [key]: tcpingEntryToPingResult(),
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

        const tcpingOutcome = await executeTcpingBatch(testable, {
          timeoutMs: 3000,
          persist: false,
          chunkSize: 15,
          signal: controller.signal,
          includeEntry: (chunk) => chunk.some((item) => Boolean(item.node.url)),
          onAborted: (remaining) => {
            clearLoadingPingStates(remaining.map((item) => item.key));
          },
          onChunk: (chunk, { results, networks, testedAt }) => {
            if (networks && Object.keys(networks).length > 0) {
              nodeInspectMap.value = {
                ...nodeInspectMap.value,
                ...(networks as Record<string, NodeInspectInfo>),
              };
            }
            const nextResults: Record<string, PingResult> = {};
            chunk.forEach(({ key }) => {
              const entry = results[key];
              nextResults[key] = tcpingEntryToPingResult(
                entry ? { ...entry, testedAt: entry.testedAt || testedAt } : undefined,
              );
            });
            nodePingMap.value = { ...nodePingMap.value, ...nextResults };
            probeProgress.value = {
              done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
              total: candidates.length,
            };
          },
          onChunkError: (chunk) => {
            const nextResults: Record<string, PingResult> = {};
            chunk.forEach(({ key }) => {
              nextResults[key] = tcpingEntryToPingResult();
            });
            nodePingMap.value = { ...nodePingMap.value, ...nextResults };
            probeProgress.value = {
              done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
              total: candidates.length,
            };
          },
        });
        if (tcpingOutcome.aborted) {
          return;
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
