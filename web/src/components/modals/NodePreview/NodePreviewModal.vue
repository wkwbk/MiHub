<script lang="ts" setup>
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue';
import { useRouter } from 'vue-router';
import type { NodeIR, SubscriptionItem } from '@/core/types.js';
import { X } from '@lucide/vue';
import { checkAdminSession } from '@/lib/api/auth.js';
import { fetchNodePreview } from '@/lib/api/resources.js';
import { isUnauthorizedApiError } from '@/lib/api/shared.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import {
  executeAgentProbeChunk,
  executeInspectBatch,
  isAbortError,
  type NodeProbePreset,
  type PingResult,
  useProbePreferences,
} from '@/composables/useNodeProbe.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import { useI18n } from '@/i18n/index.js';
import { isNetworkErrorMessage } from '@/utils/network-error.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';
import { isUdpOnlyProtocol } from '@/core/protocols/constants.js';
import { tcpingNodes } from '@/utils/ping.js';
import { getDisabledNodeSet, normalizeDisabledNodes } from '@/core/domain/disabled-nodes.js';
import { parseNodeInfo as parseCoreNodeInfo } from '@/core/node/geo-utils.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import NodeProbeControls from '@/components/nodes/NodeProbeControls.vue';
import NodeFilters from '@/components/modals/NodePreview/components/NodeFilters.vue';
import NodeCard from '@/components/modals/NodePreview/components/NodeCard.vue';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import NodeDetailModal from '@/components/modals/NodeDetailModal.vue';
import { buildPanelPath } from '@/utils/panel-path.js';

interface PreviewNodeItem {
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

const getPreviewNodeKey = (node: PreviewNodeItem | null | undefined): string => {
  if (!node) return '';
  return String(node.url || '').trim() || String(node.name || '').trim();
};

const isPreviewNodeUdpOnly = (node: PreviewNodeItem): boolean => {
  if (node.url) return isUdpOnlyProtocol(node.url);
  const proto = String(node.protocol || '').trim().toLowerCase();
  return proto === 'wireguard' || proto === 'wg' || proto === 'hysteria' || proto === 'hysteria2' || proto === 'hy2' || proto === 'tuic';
};

interface NodePreviewRequestPayload {
  userAgent: string;
  profileId?: string;
  applyTransform?: boolean;
  subscriptionId?: string;
  url?: string;
}

interface ParsedNodeInfo {
  name?: string;
  server?: string;
  port?: number | string;
  protocol?: string;
  region?: string;
}

const isDev = import.meta.env.DEV;
const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    subscriptionId?: string | null;
    subscriptionName?: string | null;
    subscriptionUrl?: string | null;
    profileId?: string | null;
    profileName?: string | null;
    apiEndpoint?: string;
  }>(),
  {
    show: false,
    subscriptionId: null,
    subscriptionName: '',
    subscriptionUrl: '',
    profileId: null,
    profileName: '',
    apiEndpoint: API_ENDPOINTS.SUB_NODES,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

// 响应式数据
const loading = ref(Boolean(props.show));
const error = ref('');
const allNodes = shallowRef<PreviewNodeItem[]>([]); // 存储所有节点
let loadSeq = 0;
const currentPage = ref(1);
const pageSize = ref(24);
const showProcessed = ref(true); // 是否显示处理后的节点名称（默认显示处理后结果）

// 筛选条件
const protocolFilter = ref('all');
const regionFilter = ref('all');
const searchQuery = ref('');

// 统计信息
const protocolStats = ref<Record<string, number>>({});
const regionStats = ref<Record<string, number>>({});
const availableProtocols = ref<string[]>([]);
const availableRegions = ref<string[]>([]);

// 节点详情弹窗状态
const detailNode = ref<PreviewNodeItem | null>(null);
const showDetailModal = ref(false);
const openNodeDetail = (node: PreviewNodeItem) => {
  detailNode.value = node;
  showDetailModal.value = true;
};

const pickingMode = ref(false);
const selectedUrls = ref(new Set<string>());

const toggleNodeSelection = (key: string) => {
  if (!key) return;
  if (selectedUrls.value.has(key)) {
    selectedUrls.value.delete(key);
  } else {
    selectedUrls.value.add(key);
  }
};

const selectAll = () => {
  filteredNodes.value.forEach((node) => {
    const key = getPreviewNodeKey(node);
    if (key) selectedUrls.value.add(key);
  });
};

const clearSelection = () => {
  selectedUrls.value.clear();
};

const { showToast } = useToastStore();
const dataStore = useDataStore();
const router = useRouter();
const { addNodesFromBulk } = useManualNodes();
const {
  probePreset,
  setProbePreset,
  agentProbeSettings,
  availableProbeCores,
  ensureProbeCoresLoaded,
} = useProbePreferences();

function openCoreManagerSettings() {
  closeModal();
  const target = `${buildPanelPath('/settings')}?focus=cores`;
  if (router) {
    void router.push(target);
  } else if (typeof window !== 'undefined') {
    window.location.assign(target);
  }
}

// 单订阅节点开关 & 延迟测速状态
const isPublicPreview = computed(() => props.apiEndpoint === API_ENDPOINTS.PUBLIC_PREVIEW);
const canManageSubscriptionNodes = computed(
  () => Boolean(props.subscriptionId) && !props.profileId && !isPublicPreview.value,
);
const allowPing = computed(() => !isPublicPreview.value);
const isAgentUnavailable = computed(() => availableProbeCores.value !== null && availableProbeCores.value.length === 0);
const hasProbeCores = computed(() => Array.isArray(availableProbeCores.value) && availableProbeCores.value.length > 0);
const nodeEnabledMap = ref<Record<string, boolean>>({});
const nodePingMap = ref<Record<string, PingResult>>({});
const nodeInspectMap = ref<Record<string, NodeInspectInfo>>({});
const isTestingLatency = ref(false);
const probeProgress = ref({ done: 0, total: 0 });
const autoDisableFailed = ref(false);
let probeController: AbortController | null = null;
let saveDisabledTimer: ReturnType<typeof setTimeout> | null = null;
let hasPendingDisabledSave = false;
let pendingDisabledSubId: string | null = null;
let pendingDisabledNodes: string[] | null = null;

const currentSubscriptionRecord = computed<SubscriptionItem | null>(() => {
  if (!props.subscriptionId) return null;
  return ((dataStore.subscriptions || []) as SubscriptionItem[]).find((s) => s?.id === props.subscriptionId) || null;
});

const disabledCount = computed(
  () =>
    allNodes.value.filter((node) => {
      const key = getPreviewNodeKey(node);
      return ((key ? nodeEnabledMap.value[key] : undefined) ?? node.enabled !== false) === false;
    }).length,
);

const enabledCount = computed(() => Math.max(0, allNodes.value.length - disabledCount.value));

const failedFilteredUrls = computed(() =>
  filteredNodes.value
    .filter((node) => {
      const key = getPreviewNodeKey(node);
      const ping = key ? nodePingMap.value[key] : undefined;
      return ping && ping.status !== 'unsupported' && (ping.status === 'timeout' || ping.status === 'error');
    })
    .map((node) => getPreviewNodeKey(node))
    .filter(Boolean),
);

const flushDisabledNodesSave = async () => {
  if (saveDisabledTimer) {
    clearTimeout(saveDisabledTimer);
    saveDisabledTimer = null;
  }
  if (!hasPendingDisabledSave) return;
  hasPendingDisabledSave = false;
  const subId = pendingDisabledSubId ?? currentSubscriptionRecord.value?.id ?? null;
  const nextDisabledNodes = pendingDisabledNodes;
  pendingDisabledSubId = null;
  pendingDisabledNodes = null;
  if (!subId || !nextDisabledNodes) return;
  const res = await dataStore.patchSubscription?.(subId, { disabledNodes: nextDisabledNodes }, { silent: true });
  if (res && !res.ok && props.show && props.subscriptionId === subId) {
    const disabledSet = getDisabledNodeSet(currentSubscriptionRecord.value);
    const restoredEnabledMap: Record<string, boolean> = {};
    allNodes.value.forEach((node) => {
      const key = getPreviewNodeKey(node);
      if (!key) return;
      restoredEnabledMap[key] = node.enabled !== false && !disabledSet.has(key);
    });
    nodeEnabledMap.value = restoredEnabledMap;
  }
};

const syncDisabledNodesToStore = (immediate = false) => {
  const targetSub = currentSubscriptionRecord.value;
  if (!targetSub) return;

  const knownNodeKeys = new Set(allNodes.value.map((n) => getPreviewNodeKey(n)).filter(Boolean));
  const preservedExternal = normalizeDisabledNodes(targetSub.disabledNodes).filter((u) => !knownNodeKeys.has(u));
  const nextLocalDisabled = allNodes.value
    .filter((n) => {
      const key = getPreviewNodeKey(n);
      return ((key ? nodeEnabledMap.value[key] : undefined) ?? n.enabled !== false) === false;
    })
    .map((n) => getPreviewNodeKey(n))
    .filter(Boolean);
  const nextDisabledNodes = Array.from(new Set([...preservedExternal, ...nextLocalDisabled]));

  pendingDisabledSubId = targetSub.id;
  pendingDisabledNodes = nextDisabledNodes;
  hasPendingDisabledSave = true;

  if (saveDisabledTimer) {
    clearTimeout(saveDisabledTimer);
    saveDisabledTimer = null;
  }
  if (immediate) {
    void flushDisabledNodesSave();
  } else {
    saveDisabledTimer = setTimeout(() => {
      void flushDisabledNodesSave();
    }, 600);
  }
};

const handleToggleNodeEnabled = (node: PreviewNodeItem, enabled: boolean) => {
  const key = getPreviewNodeKey(node);
  if (!canManageSubscriptionNodes.value || !key) return;
  nodeEnabledMap.value = {
    ...nodeEnabledMap.value,
    [key]: Boolean(enabled),
  };
  syncDisabledNodesToStore(false);
};

const setBatchNodesEnabled = (urls: string[], enabled: boolean) => {
  if (!canManageSubscriptionNodes.value || !Array.isArray(urls) || urls.length === 0) return;
  const nextMap = { ...nodeEnabledMap.value };
  let changed = false;
  for (const url of urls) {
    if (!url) continue;
    if ((nextMap[url] ?? true) !== Boolean(enabled)) {
      nextMap[url] = Boolean(enabled);
      changed = true;
    }
  }
  if (!changed) return;
  nodeEnabledMap.value = nextMap;
  syncDisabledNodesToStore(false);
};

const disableFailedNodes = () => {
  const targets = failedFilteredUrls.value;
  if (targets.length === 0) return;
  setBatchNodesEnabled(targets, false);
  showToast(t('nodePreview.disabledFailedCount', { count: targets.length }), 'info');
};

const enableAllNodes = () => {
  const targets = allNodes.value.map((n) => getPreviewNodeKey(n)).filter(Boolean);
  if (targets.length === 0) return;
  setBatchNodesEnabled(targets, true);
  showToast(t('nodePreview.enabledAllNodes'), 'success');
};

const stopTesting = () => {
  probeController?.abort();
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

const toPingState = (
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
): PingResult => {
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
};

const toTcpingState = (entry?: { status?: string; latency?: number; message?: string; testedAt?: string }): PingResult => {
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
};

const handleToggleProtocolFilter = (proto: string) => {
  const normalized = String(proto || '').trim().toLowerCase();
  if (!normalized) return;
  const matched = availableProtocols.value.find((p) => p.toLowerCase() === normalized) || proto;
  protocolFilter.value = protocolFilter.value.toLowerCase() === matched.toLowerCase() ? 'all' : matched;
};

const handleToggleRegionFilter = (region: string) => {
  const target = String(region || '').trim();
  if (!target) return;
  const matched = availableRegions.value.find((r) => r === target) || target;
  regionFilter.value = regionFilter.value === matched ? 'all' : matched;
};

const testSingleNode = async (node: PreviewNodeItem, presetOverride?: NodeProbePreset) => {
  const key = getPreviewNodeKey(node);
  if (!key || !allowPing.value) return;
  const preset = presetOverride ?? probePreset.value;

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
      showToast(extractErrorMessage(err, t('manualNodes.inspectFailed')), 'error');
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
    if (isAgentUnavailable.value) {
      showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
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
          settings: agentProbeSettings.value,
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
      const msg = extractErrorMessage(err, t('manualNodes.pingAgentFailed'));
      showToast(msg, 'warning');
      result = { status: 'error', latency: -1, mode: 'agent', message: msg, testedAt: new Date().toISOString() };
    }

    nodePingMap.value = {
      ...nodePingMap.value,
      [key]: result,
    };

    if (
      autoDisableFailed.value &&
      canManageSubscriptionNodes.value &&
      (result.status === 'timeout' || result.status === 'error')
    ) {
      setBatchNodesEnabled([key], false);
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
  const info = parseNodeInfo(node);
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
    canManageSubscriptionNodes.value &&
    !isPreviewNodeUdpOnly(node) &&
    (result.status === 'timeout' || result.status === 'error')
  ) {
    setBatchNodesEnabled([key], false);
  }
};

const testFilteredNodes = async () => {
  if (isTestingLatency.value || !allowPing.value || filteredNodes.value.length === 0) return;
  const preset = probePreset.value;
  if ((preset === 'standard' || preset === 'speed') && isAgentUnavailable.value) {
    showToast(t('manualNodes.pingAgentCoreMissing'), 'warning');
    return;
  }

  isTestingLatency.value = true;
  probeController?.abort();
  const controller = new AbortController();
  probeController = controller;
  const candidates =
    preset === 'inspect'
      ? filteredNodes.value.filter((n) => Boolean(n?.url))
      : preset === 'tcping'
        ? filteredNodes.value.filter((n) => Boolean(getPreviewNodeKey(n)))
        : filteredNodes.value.filter((n) =>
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
          showToast(t('manualNodes.inspectFailed'), 'error');
        } else if (resolvedCount < targets.length) {
          showToast(
            t('manualNodes.inspectPartial', { resolved: resolvedCount, total: targets.length }),
            'warning',
          );
        } else {
          showToast(t('manualNodes.inspectCompleted', { count: resolvedCount }), 'success');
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
        preset === 'speed' ? Math.min(10, Math.max(agentProbeSettings.value.speedConcurrency * 2, 2)) : 20;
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
            settings: agentProbeSettings.value,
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
          const msg = extractErrorMessage(err, t('manualNodes.pingAgentFailed'));
          const failUpdates: Record<string, PingResult> = {};
          const now = new Date().toISOString();
          for (let j = i; j < candidates.length; j++) {
            failUpdates[getPreviewNodeKey(candidates[j])] = { status: 'error', latency: -1, mode: 'agent', message: msg, testedAt: now };
          }
          nodePingMap.value = { ...nodePingMap.value, ...failUpdates };
          showToast(msg, 'error');
          return;
        }
        probeProgress.value = {
          done: Math.min(candidates.length, probeProgress.value.done + chunk.length),
          total: candidates.length,
        };
      }

      if (!controller.signal.aborted) {
        if (autoDisableFailed.value && canManageSubscriptionNodes.value) {
          const toDisable = candidates
            .filter((node) => {
              const ping = nodePingMap.value[getPreviewNodeKey(node)];
              return ping && (ping.status === 'timeout' || ping.status === 'error');
            })
            .map((node) => getPreviewNodeKey(node));
          if (toDisable.length > 0) {
            setBatchNodesEnabled(toDisable, false);
            showToast(t('nodePreview.autoDisabledFailedCount', { count: toDisable.length }), 'info');
          }
        }
        showToast(t('manualNodes.pingAgentCompleted', { ok: okCount, total: candidates.length }), 'success');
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
        const info = parseNodeInfo(node);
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

    if (!controller.signal.aborted && autoDisableFailed.value && canManageSubscriptionNodes.value) {
      const toDisable = testable
        .filter(({ key }) => {
          const ping = nodePingMap.value[key];
          return ping && (ping.status === 'timeout' || ping.status === 'error');
        })
        .map(({ key }) => key);
      if (toDisable.length > 0) {
        setBatchNodesEnabled(toDisable, false);
        showToast(t('nodePreview.autoDisabledFailedCount', { count: toDisable.length }), 'info');
      }
    }
  } catch (err: unknown) {
    if (!controller.signal.aborted && !isAbortError(err)) {
      showToast(extractErrorMessage(err, t('manualNodes.pingAgentFailed')), 'error');
    }
  } finally {
    if (probeController === controller) {
      probeController = null;
    }
    isTestingLatency.value = false;
  }
};

const handleSaveSelection = async () => {
  if (selectedUrls.value.size === 0) {
    showToast(t('nodePreview.selectAtLeastOne'), 'warning');
    return;
  }

  try {
    const keys = Array.from(selectedUrls.value);

    const nodeByKey = new Map(allNodes.value.map((n) => [getPreviewNodeKey(n), n]));
    const nodesToAdd = keys
      .map((key) => nodeByKey.get(key))
      .filter((n): n is PreviewNodeItem => Boolean(n))
      .map((originalNode) => {
        const isRaw = Boolean(originalNode.rawFormat && originalNode.rawConfig && typeof originalNode.rawConfig === 'object');
        return {
          name: (originalNode.name || 'Pick').split('#')[0].trim(),
          url: originalNode.url || '',
          enabled: true,
          ...(originalNode.protocol ? { protocol: originalNode.protocol } : {}),
          ...(originalNode.server ? { server: originalNode.server } : {}),
          ...(originalNode.port ? { port: Number(originalNode.port) || undefined } : {}),
          ...(originalNode.dialerProxy ? { dialerProxy: originalNode.dialerProxy } : {}),
          ...(isRaw
            ? {
                rawFormat: originalNode.rawFormat,
                rawConfig: originalNode.rawConfig,
                isManualNode: true,
              }
            : {}),
        };
      });

    const res = await addNodesFromBulk(nodesToAdd);
    if (!res?.ok) {
      return;
    }

    showToast(t('nodePreview.extractedToManual', { count: nodesToAdd.length }), 'success');

    pickingMode.value = false;
    selectedUrls.value.clear();
  } catch (err: unknown) {
    showToast(t('nodePreview.saveSelectionFailed', { message: extractErrorMessage(err) }), 'error');
  }
};

// 计算属性
const title = computed(() => {
  if (props.profileName) {
    return props.profileName;
  }
  return props.subscriptionName || t('nodePreview.unknownSubscription');
});

const subtitle = computed(() => {
  return props.profileId ? t('nodePreview.profileSubtitle') : t('nodePreview.subscriptionSubtitle');
});

// 过滤后的节点
const filteredNodes = computed(() => {
  let result = allNodes.value;

  // 协议过滤
  if (protocolFilter.value && protocolFilter.value !== 'all') {
    result = result.filter((node) => node.protocol === protocolFilter.value);
  }

  // 地区过滤
  if (regionFilter.value && regionFilter.value !== 'all') {
    result = result.filter((node) => node.region === regionFilter.value);
  }

  // 搜索过滤
  if (searchQuery.value && searchQuery.value.trim()) {
    const query = searchQuery.value.toLowerCase().trim();
    const normalizedHostQuery = query.replace(/^\[|\]$/g, '');
    result = result.filter((node) => {
      if (
        (node.name || '').toLowerCase().includes(query) ||
        (node.protocol || '').toLowerCase().includes(query) ||
        (node.region || '').toLowerCase().includes(query)
      ) {
        return true;
      }

      const resolvedInfo = parseNodeInfo(node);
      const serverHost = String(resolvedInfo.server || '')
        .trim()
        .replace(/^\[|\]$/g, '')
        .toLowerCase();
      if (!serverHost) return false;

      if (serverHost.includes(query) || (normalizedHostQuery && serverHost.includes(normalizedHostQuery))) {
        return true;
      }

      const serverPort = String(resolvedInfo.port || '').trim();
      if (serverPort) {
        const hostPort = serverHost.includes(':') ? `[${serverHost}]:${serverPort}` : `${serverHost}:${serverPort}`;
        const bareHostPort = `${serverHost}:${serverPort}`;
        if (hostPort.includes(query) || bareHostPort.includes(query)) {
          return true;
        }
      }

      return false;
    });
  }

  return result;
});

// 当前页显示的节点
const paginatedNodes = computed(() => {
  const result = filteredNodes.value;
  const startIndex = (currentPage.value - 1) * pageSize.value;
  const endIndex = startIndex + pageSize.value;
  return result.slice(startIndex, endIndex);
});

// 分页信息
const totalPages = computed(() => {
  return Math.ceil(filteredNodes.value.length / pageSize.value);
});

// 总节点数（过滤后）
const filteredTotalCount = computed(() => {
  return filteredNodes.value.length;
});

const resetState = () => {
  loadSeq += 1;
  probeController?.abort();
  probeController = null;
  loading.value = false;
  currentPage.value = 1;
  protocolFilter.value = 'all';
  regionFilter.value = 'all';
  searchQuery.value = '';
  showProcessed.value = true;
  error.value = '';
  allNodes.value = [];
  protocolStats.value = {};
  regionStats.value = {};
  availableProtocols.value = [];
  availableRegions.value = [];
  pickingMode.value = false;
  selectedUrls.value.clear();
  nodeEnabledMap.value = {};
  nodePingMap.value = {};
  nodeInspectMap.value = {};
  probeProgress.value = { done: 0, total: 0 };
  isTestingLatency.value = false;
};

const closeModal = () => {
  void flushDisabledNodesSave();
  emit('update:show', false);
};

// 监听弹窗显示状态
watch(
  () => props.show,
  (newVal) => {
    if (newVal) {
      if (allowPing.value) {
        void ensureProbeCoresLoaded();
      }
      loadNodes();
    } else {
      void flushDisabledNodesSave();
      showDetailModal.value = false;
      detailNode.value = null;
      resetState();
    }
  },
);

onMounted(() => {
  if (props.show) {
    if (allowPing.value) {
      void ensureProbeCoresLoaded();
    }
    loadNodes();
  }
});

onUnmounted(() => {
  probeController?.abort();
  void flushDisabledNodesSave();
});

// 监听筛选条件变化，重置页码
watch([protocolFilter, regionFilter, searchQuery], () => {
  currentPage.value = 1;
});

// 监听 showProcessed 变化，重新加载节点
watch(showProcessed, () => {
  loadNodes();
});

// 加载节点数据
const loadNodes = async () => {
  if (!props.show) return;

  const seq = ++loadSeq;
  loading.value = true;
  error.value = '';

  try {
    const requestData: NodePreviewRequestPayload = {
      userAgent: 'v2rayN/7.23',
    };

    if (props.profileId) {
      requestData.profileId = props.profileId;
      // 仅在订阅组模式下传递 applyTransform 参数
      requestData.applyTransform = showProcessed.value;
    } else if (props.subscriptionId) {
      requestData.subscriptionId = props.subscriptionId;
    } else if (props.subscriptionUrl) {
      requestData.url = props.subscriptionUrl;
    } else {
      throw new Error(t('nodePreview.missingParams'));
    }

    if (isDev) {
      console.debug('[Preview] Sending request to:', props.apiEndpoint, requestData);
    }

    const data = await fetchNodePreview<{
      success?: boolean;
      error?: string;
      nodes?: PreviewNodeItem[];
      stats?: {
        protocols?: Record<string, number>;
        regions?: Record<string, number>;
      };
    }>(props.apiEndpoint, requestData);
    if (seq !== loadSeq) return;
    if (isDev) {
      console.debug('[Preview] Data received:', data);
    }

    if (!data.success) {
      throw new Error(String(data.error || t('nodePreview.fetchFailed')));
    }

    allNodes.value = Array.isArray(data.nodes) ? data.nodes : [];
    const disabledSet = getDisabledNodeSet(currentSubscriptionRecord.value);
    const nextEnabledMap: Record<string, boolean> = {};
    allNodes.value.forEach((node) => {
      const key = getPreviewNodeKey(node);
      if (!key) return;
      nextEnabledMap[key] = node.enabled !== false && !disabledSet.has(key);
    });
    nodeEnabledMap.value = nextEnabledMap;
    nodePingMap.value = {};
    nodeInspectMap.value = {};
    const nextProtocolStats: Record<string, number> =
      data.stats?.protocols && Object.keys(data.stats.protocols).length > 0 ? { ...data.stats.protocols } : {};
    const nextRegionStats: Record<string, number> =
      data.stats?.regions && Object.keys(data.stats.regions).length > 0 ? { ...data.stats.regions } : {};
    if (allNodes.value.length > 0 && Object.keys(nextProtocolStats).length === 0) {
      for (const node of allNodes.value) {
        const proto = String(node.protocol || 'unknown').trim() || 'unknown';
        nextProtocolStats[proto] = (nextProtocolStats[proto] || 0) + 1;
      }
    }
    if (allNodes.value.length > 0 && Object.keys(nextRegionStats).length === 0) {
      for (const node of allNodes.value) {
        const region = String(node.region || '其他').trim() || '其他';
        nextRegionStats[region] = (nextRegionStats[region] || 0) + 1;
      }
    }
    protocolStats.value = nextProtocolStats;
    regionStats.value = nextRegionStats;

    // 更新可用筛选选项
    // 协议类型按常见程度排序
    const protocolOrder = ['vmess', 'vless', 'trojan', 'ss', 'ssr', 'hysteria2', 'tuic', 'socks5', 'anytls', 'unknown'];
    availableProtocols.value = Object.keys(protocolStats.value)
      .filter((key) => key.trim() !== '')
      .sort((a, b) => {
        const aIndex = protocolOrder.indexOf(a.toLowerCase());
        const bIndex = protocolOrder.indexOf(b.toLowerCase());
        if (aIndex === -1 && bIndex === -1) return a.localeCompare(b);
        if (aIndex === -1) return 1;
        if (bIndex === -1) return -1;
        return aIndex - bIndex;
      });

    // 地区按常见地区优先排序
    const regionOrder = [
      '香港',
      '台湾',
      '新加坡',
      '日本',
      '美国',
      '韩国',
      '英国',
      '德国',
      '法国',
      '加拿大',
      '澳大利亚',
      '其他',
    ];
    availableRegions.value = Object.keys(regionStats.value)
      .filter((key) => key.trim() !== '')
      .sort((a, b) => {
        const aIndex = regionOrder.indexOf(a);
        const bIndex = regionOrder.indexOf(b);
        if (aIndex === -1 && bIndex === -1) return a.localeCompare(b);
        if (aIndex === -1) return 1;
        if (bIndex === -1) return -1;
        return aIndex - bIndex;
      });

    // 重置页码
    currentPage.value = 1;
  } catch (err: unknown) {
    if (seq !== loadSeq) return;
    // 提供更友好的错误信息（文案与 useNodePreview.js 保持同一套 key）
    if (isUnauthorizedApiError(err)) {
      try {
        await checkAdminSession();
        if (seq !== loadSeq) return;
        error.value = t('nodePreview.authAbnormal');
      } catch {
        if (seq !== loadSeq) return;
        error.value = t('nodePreview.authFailed');
      }
    } else if (isNetworkErrorMessage(extractErrorMessage(err))) {
      error.value = t('nodePreview.networkFailed');
    } else {
      error.value = extractErrorMessage(err, t('nodePreview.loadFailed'));
    }

    allNodes.value = [];
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
    }
  }
};

const parsedNodeInfoCache = new WeakMap<PreviewNodeItem, ParsedNodeInfo>();

// 解析节点信息
const parseNodeInfo = (node: PreviewNodeItem): ParsedNodeInfo => {
  if (node && typeof node === 'object' && parsedNodeInfoCache.has(node)) {
    return parsedNodeInfoCache.get(node)!;
  }
  const result: ParsedNodeInfo = {
    name: node.name,
    server: node.server || '',
    port: node.port || '',
    protocol: node.protocol,
    region: node.region,
  };

  // 如果后端已经返回了服务器和端口，直接使用，不再前端解析
  if (result.server && result.port) {
    if (node && typeof node === 'object') {
      parsedNodeInfoCache.set(node, result);
    }
    return result;
  }

  const fallback = node.url ? parseCoreNodeInfo(node.url) : null;
  if (fallback) {
    result.server = fallback.server || result.server;
    result.port = fallback.port || result.port;
  }

  if (node && typeof node === 'object') {
    parsedNodeInfoCache.set(node, result);
  }
  return result;
};

const nodeListStartRef = ref<HTMLElement | null>(null);
const nodeListScrollRef = ref<HTMLElement | null>(null);

// 分页控件
const goToPage = (page: number) => {
  if (page >= 1 && page <= totalPages.value && page !== currentPage.value) {
    currentPage.value = page;
    nextTick(() => {
      if (nodeListScrollRef.value && nodeListScrollRef.value.scrollTop > 0) {
        scrollToPaginationStart(nodeListScrollRef.value);
      }
      scrollToPaginationStart(nodeListStartRef.value);
    });
  }
};
</script>

<template>
  <Dialog :open="show" @update:open="(value) => !value && !showDetailModal && closeModal()">
    <DialogContent :aria-describedby="undefined" size="6xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1 space-y-0.5">
            <div class="flex items-center gap-2">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
              <DialogTitle class="truncate sm:text-lg tracking-tight">
                {{ title }}
              </DialogTitle>
            </div>
            <p class="text-xs text-fg-subtle pl-3.5">
              {{ subtitle }}
            </p>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button
              v-if="profileId && apiEndpoint !== API_ENDPOINTS.PUBLIC_PREVIEW"
              :class="
                pickingMode
                  ? 'bg-active text-fg border-line-strong'
                  : 'bg-transparent border-line text-fg-muted hover:bg-hover'
              "
              class="inline-flex h-8 items-center justify-center px-3 text-xs font-medium rounded-md border transition-colors shadow-none whitespace-nowrap"
              type="button"
              @click="pickingMode = !pickingMode"
            >
              {{ pickingMode ? t('nodePreview.exitPicking') : t('nodePreview.pickNodes') }}
            </button>
            <button
              :aria-label="t('common.close')"
              class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-subtle hover:text-fg hover:bg-hover hover:border-line-strong transition-colors"
              type="button"
              @click="closeModal"
            >
              <X class="w-4 h-4" />
            </button>
          </div>
        </div>
      </DialogHeader>

      <DialogBody>
        <!-- 统计信息 (Exposed Hairline Grid Style) -->
        <div
          v-if="!loading && !error && Object.keys(protocolStats).length > 0"
          class="grid grid-cols-2 lg:grid-cols-4 gap-px bg-line border border-line rounded-md overflow-hidden mb-4"
        >
          <div class="bg-inset px-3.5 py-3 sm:p-4">
            <div class="text-xs font-medium text-fg-subtle uppercase tracking-wider">
              {{ t('nodePreview.nodesTotal') }}
            </div>
            <div class="mt-1 text-xl font-semibold font-mono text-fg">
              {{ allNodes.length }}
            </div>
          </div>
          <div class="bg-inset px-3.5 py-3 sm:p-4">
            <div class="text-xs font-medium text-fg-subtle uppercase tracking-wider">
              {{ t('nodePreview.protocolTypes') }}
            </div>
            <div class="mt-1 text-xl font-semibold font-mono text-fg">
              {{ Object.keys(protocolStats).length }}
            </div>
          </div>
          <div class="bg-inset px-3.5 py-3 sm:p-4">
            <div class="text-xs font-medium text-fg-subtle uppercase tracking-wider">
              {{ t('nodePreview.regionsCount') }}
            </div>
            <div class="mt-1 text-xl font-semibold font-mono text-fg">
              {{ Object.keys(regionStats).length }}
            </div>
          </div>
          <div class="bg-inset px-3.5 py-3 sm:p-4">
            <div class="text-xs font-medium text-fg-subtle uppercase tracking-wider">
              {{ t('nodePreview.totalPages') }}
            </div>
            <div class="mt-1 text-xl font-semibold font-mono text-fg">
              {{ totalPages }}
            </div>
          </div>
        </div>

        <!-- 筛选控件 - 统一响应式布局 -->
        <NodeFilters
          v-if="!loading && !error && Object.keys(protocolStats).length > 0"
          :api-endpoint="apiEndpoint"
          :available-protocols="availableProtocols"
          :available-regions="availableRegions"
          :profile-id="profileId"
          :protocol-filter="protocolFilter"
          :region-filter="regionFilter"
          :search-query="searchQuery"
          :show-processed="showProcessed"
          class="mb-4"
          @update:search-query="searchQuery = $event"
          @update:protocol-filter="protocolFilter = $event"
          @update:region-filter="regionFilter = $event"
          @update:show-processed="showProcessed = $event"
        />

        <!-- 测速与节点启用控制栏（仅后台预览显示） -->
        <div
          v-if="!loading && !error && allNodes.length > 0 && allowPing"
          class="mb-4 flex flex-wrap items-center justify-between gap-2.5 rounded-md border border-line bg-inset/60 px-3.5 py-2.5 text-xs"
        >
          <div class="flex flex-wrap items-center gap-2">
            <NodeProbeControls
              :disabled="filteredNodes.length === 0"
              :is-agent-unavailable="isAgentUnavailable"
              :is-probing="isTestingLatency"
              :preset="probePreset"
              :progress="probeProgress"
              :show-install-core="true"
              run-test-id="preview-test-latency-btn"
              select-test-id="preview-probe-preset-select"
              stop-test-id="preview-stop-probe-btn"
              @install-core="openCoreManagerSettings"
              @run="testFilteredNodes"
              @stop="stopTesting"
              @update:preset="setProbePreset"
            />

            <button
              v-if="canManageSubscriptionNodes && failedFilteredUrls.length > 0"
              class="inline-flex h-8 items-center gap-1 whitespace-nowrap rounded-md border border-red-500/40 bg-red-500/10 px-2.5 text-status-danger hover:bg-red-500/20 transition-colors"
              type="button"
              @click="disableFailedNodes"
            >
              {{ t('nodePreview.disableFailedAction', { count: failedFilteredUrls.length }) }}
            </button>

            <button
              v-if="canManageSubscriptionNodes && disabledCount > 0"
              class="inline-flex h-8 items-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent px-2.5 text-fg-muted hover:border-line-strong hover:text-fg transition-colors"
              type="button"
              @click="enableAllNodes"
            >
              {{ t('nodePreview.enableAllAction') }}
            </button>
          </div>

          <div v-if="canManageSubscriptionNodes" class="flex flex-wrap items-center gap-3">
            <span class="font-mono text-fg-muted">
              {{ t('nodePreview.enabledSummary', { enabled: enabledCount, total: allNodes.length }) }}
            </span>
            <label class="inline-flex h-8 items-center gap-2 text-fg-muted cursor-pointer">
              <span>{{ t('nodePreview.autoDisableFailedLabel') }}</span>
              <Switch v-model="autoDisableFailed" />
            </label>
          </div>
        </div>

        <!-- 节点列表 -->
        <div ref="nodeListStartRef" class="flex-1 overflow-hidden bg-transparent" style="min-height: 0">
          <div ref="nodeListScrollRef" class="h-full overflow-y-auto">
            <!-- 加载状态 -->
            <div v-if="loading" class="flex h-64 items-center justify-center">
              <div class="rounded-md border border-line bg-inset px-8 py-8 text-center shadow-none">
                <div class="inline-block animate-spin rounded-full h-6 w-6 border-b-2 border-line-strong"></div>
                <p class="mt-3 text-xs text-fg-subtle">
                  {{ t('nodePreview.loadingNodes') }}
                </p>
              </div>
            </div>

            <!-- 错误状态 -->
            <div v-else-if="error" class="flex h-64 items-center justify-center">
              <div class="rounded-md border border-line bg-inset px-8 py-8 text-center shadow-none">
                <div class="flex items-center justify-center gap-2 text-sm text-red-500">
                  <span class="h-1.5 w-1.5 rounded-full bg-red-500"></span>
                  <span>{{ error }}</span>
                </div>
                <button
                  class="h-8 inline-flex items-center justify-center mt-4 rounded-md bg-accent px-4 text-xs font-medium text-accent-fg transition-colors hover:opacity-90"
                  @click="loadNodes"
                >
                  {{ t('common.retry') }}
                </button>
              </div>
            </div>

            <!-- 无数据状态 -->
            <div v-else-if="paginatedNodes.length === 0" class="flex h-64 items-center justify-center">
              <div class="rounded-md border border-dashed border-line bg-transparent px-8 py-8 text-center">
                <p class="text-xs text-fg-subtle">
                  {{ t('nodePreview.noMatchingNodes') }}
                </p>
              </div>
            </div>

            <!-- 节点卡片视图 -->
            <div v-else class="flex h-full flex-col">
              <NodeCard
                :allow-ping="allowPing"
                :has-probe-cores="hasProbeCores"
                :node-enabled-map="nodeEnabledMap"
                :node-inspect-map="nodeInspectMap"
                :node-ping-map="nodePingMap"
                :nodes="paginatedNodes"
                :parse-node-info="parseNodeInfo"
                :selected-urls="selectedUrls"
                :selection-mode="pickingMode"
                :show-node-switch="canManageSubscriptionNodes"
                @detail="openNodeDetail"
                @filter-protocol="handleToggleProtocolFilter"
                @filter-region="handleToggleRegionFilter"
                @inspect="(node) => testSingleNode(node, 'inspect')"
                @ping="testSingleNode"
                @speed-test="(node) => testSingleNode(node, 'speed')"
                @toggle-enabled="handleToggleNodeEnabled"
                @toggle-select="toggleNodeSelection"
              />
            </div>
          </div>
        </div>

        <PanelPagination
          v-if="!loading && !error"
          :current-page="currentPage"
          :items-per-page="pageSize"
          :total-items="filteredTotalCount"
          :total-pages="totalPages"
          class="mt-4 rounded-none border-0 border-t border-line bg-transparent px-0 pb-0 pt-4 shadow-none shrink-0"
          show-total-items
          variant="panel"
          @change-page="goToPage"
        />
      </DialogBody>

      <DialogFooter v-if="pickingMode">
        <div class="flex w-full flex-wrap items-center justify-between gap-3">
          <div class="flex flex-col">
            <span class="text-xs text-fg-muted uppercase tracking-wider font-semibold">
              {{ t('nodePreview.pickingMode') }}
            </span>
            <span class="text-xs font-medium text-fg-muted">
              {{ t('nodePreview.selectedNodesPrefix') }}
              <span class="text-sm font-mono font-bold text-fg">{{ selectedUrls.size }}</span>
              {{ t('nodePreview.selectedNodesSuffix') }}
            </span>
          </div>
          <div class="flex flex-wrap items-center justify-end gap-3">
            <button
              class="h-9 inline-flex items-center justify-center whitespace-nowrap px-4 bg-transparent hover:bg-hover border border-line text-fg-muted hover:text-fg font-medium text-sm rounded-md transition-colors"
              type="button"
              @click="selectAll"
            >
              {{ t('actions.selectAll') }}
            </button>
            <button
              class="h-9 inline-flex items-center justify-center whitespace-nowrap px-4 bg-transparent hover:bg-hover border border-line text-fg-muted hover:text-fg font-medium text-sm rounded-md transition-colors"
              type="button"
              @click="clearSelection"
            >
              {{ t('common.clear') }}
            </button>
            <button
              class="h-9 inline-flex items-center justify-center whitespace-nowrap px-4 font-semibold text-sm rounded-md transition-colors bg-accent text-accent-fg hover:opacity-90 border border-accent"
              type="button"
              @click="handleSaveSelection"
            >
              {{ t('nodePreview.saveSelection') }}
            </button>
          </div>
        </div>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <NodeDetailModal
    v-model:show="showDetailModal"
    :inspect-info="detailNode ? nodeInspectMap[getPreviewNodeKey(detailNode)] : undefined"
    :node="detailNode!"
  />
</template>
