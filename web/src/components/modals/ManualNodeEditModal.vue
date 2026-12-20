<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import * as yaml from 'js-yaml';
import type { ManualNodeItem, ParseSubscriptionNodeItem } from '@/core/types.js';
import { ArrowRightCircle, ClipboardList, CloudUpload, FileText, Link2, Loader2, Tag } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import RecordConflictBanner from '@/components/ui/RecordConflictBanner.vue';
import ProfileAssignSelector from '@/components/shared/ProfileAssignSelector.vue';
import type { RecordConflictBannerModel } from '@/stores/useDataStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { Input } from '@/components/ui/input/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import LineNumberTextarea from '@/components/ui/LineNumberTextarea.vue';
import { useSubscriptions } from '@/composables/useSubscriptions.js';
import { isClientProxyConfigLine, needsServerParsing, useBulkImportLogic } from '@/composables/useBulkImportLogic.js';
import { useManualNodes } from '@/composables/useManualNodes.js';
import { isManualNodeEntry } from '@/composables/manual-nodes/filters.js';
import { detectNodeProtocol } from '@/core/protocols/constants.js';
import { hasExplicitNodeName, reconcileImportedManualNodes } from '@/composables/manual-nodes/node-identity.js';
import { isRawConfigManualNode } from '@/core/utils/url-validators.js';
import { generateNodeId, generateSubscriptionId } from '@/core/utils/id.js';
import { appendResourcesToProfiles } from '@/utils/profile-assignment.js';
import { useI18n } from '@/i18n/index.js';
import { parseSubscriptionContent } from '@/lib/api.js';
import { IMPORT_FILE_ACCEPT, pickLocalFile, readFilesAsText } from '@/utils/import-file.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { buildAutoTagName } from '@/utils/auto-tag-name.js';
import { applyItemTags, normalizeTagList } from '@/utils/tags.js';
import { cleanNodeUrl } from '@/core/node/node-cleaner.js';
import { extractNodeName } from '@/core/node/node-name.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    isNew?: boolean;
    isSaving?: boolean;
    editingNode?: ManualNodeItem | null;
    tags?: string[];
    conflict?: RecordConflictBannerModel | null;
  }>(),
  {
    show: false,
    isNew: false,
    isSaving: false,
    editingNode: null,
    tags: () => [],
    conflict: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'update:editingNode': [value: ManualNodeItem | null];
  confirm: [];
  'input-url': [event: Event];
  'reload-conflict': [];
  'force-save-conflict': [];
}>();

const editingNodeTargetProfileIds = computed<string[]>({
  get: () => {
    const raw = (props.editingNode as Record<string, unknown> | null)?.targetProfileIds;
    return Array.isArray(raw) ? raw.filter((id): id is string => typeof id === 'string') : [];
  },
  set: (ids: string[]) => {
    updateEditingNode({ targetProfileIds: ids } as Partial<ManualNodeItem>);
  },
});

const updateEditingNode = (patch: Partial<ManualNodeItem>): ManualNodeItem | null => {
  if (!props.editingNode) return null;
  const nextNode: ManualNodeItem = {
    ...props.editingNode,
    ...patch,
  };
  emit('update:editingNode', nextNode);
  return nextNode;
};
const dataStore = useDataStore();
const { showToast } = useToastStore();
const { t } = useI18n();

const { addSubscriptionsFromBulk, addSubscription } = useSubscriptions();
const { addNodesFromBulk, batchRenameNodes } = useManualNodes();
const { handleBulkImport } = useBulkImportLogic({ addSubscriptionsFromBulk, addNodesFromBulk, batchRenameNodes });

// [文件导入] 新增节点时支持选择本地文件，内容直接填入编辑框，复用多行预览与批量导入流程
const fileAccept = IMPORT_FILE_ACCEPT;
const fileNameHint = ref('');
const isReadingFile = ref(false);
const isImportingBulk = ref(false);
const isSavingAsLocalSub = ref(false);

// [原生配置节点编辑] !isNew && isRawConfigManualNode 时用 YAML/JSON 文本框编辑 rawConfig
const isEditingRawNode = computed(() => !props.isNew && isRawConfigManualNode(props.editingNode));
const rawConfigText = ref('');
const rawConfigError = ref('');

// [后端真实解析预览] 新增模式粘贴 Clash YAML / Sing-Box JSON / Base64 / Surge / QX 时调用后端真实解析
const isParsingPreview = ref(false);
const serverDetectedFormat = ref('');
const serverParsedNodes = ref<ParseSubscriptionNodeItem[]>([]);
const serverParseError = ref('');
const enabledServerProtocols = ref<Set<string>>(new Set());
let previewTimer: ReturnType<typeof setTimeout> | null = null;
let previewSeq = 0;

const FORMAT_LABELS: Record<string, string> = {
  'clash-yaml': 'Clash / Mihomo YAML',
  'clash-json': 'Clash JSON',
  'singbox-json': 'Sing-Box JSON',
  'json-list': 'JSON List',
  base64: 'Base64',
  'base64+clash-yaml': 'Base64 (Clash YAML)',
  'base64+singbox-json': 'Base64 (Sing-Box JSON)',
  surge: 'Surge',
  quanx: 'Quantumult X',
  uri: 'URI List',
};

const isServerParseInput = computed(() => {
  if (!props.isNew) return false;
  const raw = (props.editingNode?.url || '').trim();
  return Boolean(raw) && needsServerParsing(raw);
});

const serverProtocolStats = computed(() => {
  const counts = new Map<string, number>();
  for (const node of serverParsedNodes.value) {
    const p = String(node.protocol || 'unknown').toLowerCase();
    counts.set(p, (counts.get(p) || 0) + 1);
  }
  return Array.from(counts.entries())
    .map(([protocol, count]) => ({ protocol, count }))
    .sort((a, b) => b.count - a.count || a.protocol.localeCompare(b.protocol));
});

const filteredServerParsedNodes = computed(() => {
  if (serverParsedNodes.value.length === 0) return [];
  const enabled = enabledServerProtocols.value;
  if (enabled.size === 0) return [];
  return serverParsedNodes.value.filter((n) => enabled.has(String(n.protocol || 'unknown').toLowerCase()));
});

const toggleServerProtocol = (protocol: string) => {
  const next = new Set(enabledServerProtocols.value);
  if (next.has(protocol)) {
    next.delete(protocol);
  } else {
    next.add(protocol);
  }
  enabledServerProtocols.value = next;
};

const resetServerPreview = () => {
  previewSeq++;
  if (previewTimer) {
    clearTimeout(previewTimer);
    previewTimer = null;
  }
  isParsingPreview.value = false;
  serverDetectedFormat.value = '';
  serverParsedNodes.value = [];
  serverParseError.value = '';
  enabledServerProtocols.value = new Set();
};

const runServerPreview = async (rawText: string) => {
  const seq = ++previewSeq;
  isParsingPreview.value = true;
  serverParseError.value = '';
  try {
    const res = await parseSubscriptionContent(rawText);
    if (seq !== previewSeq) return;
    if (res?.success && res.data && Array.isArray(res.data.nodes)) {
      serverDetectedFormat.value = res.data.detectedFormat || '';
      serverParsedNodes.value = res.data.nodes;
      const protos = new Set<string>();
      for (const n of res.data.nodes) {
        protos.add(String(n.protocol || 'unknown').toLowerCase());
      }
      enabledServerProtocols.value = protos;
      if (res.data.nodes.length === 0) {
        serverParseError.value = t('manualNodes.serverPreviewEmpty');
      }
    } else {
      serverParsedNodes.value = [];
      serverDetectedFormat.value = '';
      enabledServerProtocols.value = new Set();
      serverParseError.value = String(res?.error || t('manualNodes.serverPreviewEmpty'));
    }
  } catch (err: unknown) {
    if (seq !== previewSeq) return;
    serverParsedNodes.value = [];
    serverDetectedFormat.value = '';
    enabledServerProtocols.value = new Set();
    serverParseError.value = extractErrorMessage(err, t('manualNodes.serverPreviewFailed'));
  } finally {
    if (seq === previewSeq) {
      isParsingPreview.value = false;
    }
  }
};

const scheduleServerPreview = (rawText: string, immediate = false) => {
  if (previewTimer) {
    clearTimeout(previewTimer);
    previewTimer = null;
  }
  const trimmed = rawText.trim();
  if (!props.show || !props.isNew || !trimmed || !needsServerParsing(trimmed)) {
    resetServerPreview();
    return;
  }
  if (immediate) {
    void runServerPreview(rawText);
    return;
  }
  previewTimer = setTimeout(() => {
    void runServerPreview(rawText);
  }, 300);
};

watch(
  [() => props.show, () => props.isNew, () => props.editingNode?.id, () => props.editingNode?.url],
  ([visible, isNewFlag, _id, url], prev) => {
    if (!visible) {
      resetServerPreview();
      rawConfigError.value = '';
      fileNameHint.value = '';
      return;
    }
    if (!isNewFlag && isRawConfigManualNode(props.editingNode)) {
      const recordChanged = !prev || !prev[0] || prev[2] !== _id;
      if (recordChanged) {
        rawConfigError.value = '';
        const cfg = props.editingNode?.rawConfig || {};
        if (props.editingNode?.rawFormat === 'clash') {
          try {
            rawConfigText.value = yaml.dump(cfg, { lineWidth: -1, noRefs: true });
          } catch {
            rawConfigText.value = JSON.stringify(cfg, null, 2);
          }
        } else {
          rawConfigText.value = JSON.stringify(cfg, null, 2);
        }
      }
      resetServerPreview();
      return;
    }
    if (isNewFlag) {
      scheduleServerPreview(String(url || ''), false);
    } else {
      resetServerPreview();
    }
  },
  { immediate: true },
);

onUnmounted(() => {
  if (previewTimer) {
    clearTimeout(previewTimer);
    previewTimer = null;
  }
});

const openFilePicker = async () => {
  const files = await pickLocalFile({ accept: fileAccept, multiple: true });
  if (!files.length || !props.editingNode) return;

  isReadingFile.value = true;
  try {
    const { text, fileCount } = await readFilesAsText(files);
    if (!text.trim()) {
      fileNameHint.value = t('manualNodes.fileImportEmpty');
      return;
    }
    // 合并进编辑框（已有内容则追加），交给后端真实解析或既有多行逻辑
    const existing = (props.editingNode.url || '').trim();
    const nextUrl = existing ? `${existing}\n${text}` : text;
    fileNameHint.value = fileCount > 1 ? t('manualNodes.fileImportPickedMulti', { count: fileCount }) : files[0].name;

    // 自动填充标签（用文件名），用户无需手填；已有标签时不覆盖
    const patch: Partial<ManualNodeItem> = { url: nextUrl };
    if (normalizeTagList(props.editingNode.tags).length === 0) {
      const autoTag = buildAutoTagName({ fileName: files[0].name });
      patch.tags = autoTag ? [autoTag] : [];
    }
    updateEditingNode(patch);
    if (needsServerParsing(nextUrl)) {
      scheduleServerPreview(nextUrl, true);
    }
  } catch (error: unknown) {
    console.error('读取文件失败:', error);
    fileNameHint.value = extractErrorMessage(error, t('manualNodes.fileImportFailed'));
  } finally {
    isReadingFile.value = false;
  }
};

// 浮动标签状态
const nameFocused = ref(false);

const PROTOCOL_BADGE_MAP: Record<string, { name: string; color: string }> = {
  anytls: { name: 'AnyTLS', color: 'slate' },
  hysteria2: { name: 'HY2', color: 'purple' },
  hysteria: { name: 'Hysteria', color: 'fuchsia' },
  ssr: { name: 'SSR', color: 'rose' },
  tuic: { name: 'TUIC', color: 'cyan' },
  ss: { name: 'SS', color: 'orange' },
  vmess: { name: 'VMess', color: 'teal' },
  vless: { name: 'VLess', color: 'blue' },
  trojan: { name: 'Trojan', color: 'red' },
  wireguard: { name: 'WG', color: 'teal' },
  masque: { name: 'MASQUE', color: 'violet' },
  openvpn: { name: 'OpenVPN', color: 'amber' },
  tailscale: { name: 'Tailscale', color: 'slate' },
  juicity: { name: 'Juicity', color: 'indigo' },
  ssh: { name: 'SSH', color: 'slate' },
  socks5: { name: 'SOCKS5', color: 'lime' },
  snell: { name: 'Snell', color: 'indigo' },
  naive: { name: 'Naive', color: 'pink' },
  mieru: { name: 'Mieru', color: 'teal' },
  mierus: { name: 'Mieru', color: 'teal' },
  ssd: { name: 'SSD', color: 'sky' },
  http: { name: 'HTTP', color: 'green' },
  https: { name: 'HTTPS', color: 'emerald' },
};

// 协议检测
const getProtocol = (url?: string) => {
  if (!url) return null;
  const trimmed = url.trim();
  if (!trimmed) return null;
  if (/^v2rayn:\/\//i.test(trimmed)) return { name: 'v2rayN', color: 'blue' };
  const protocol = detectNodeProtocol(trimmed);
  return PROTOCOL_BADGE_MAP[protocol] || null;
};

// 解析批量导入的节点列表（仅用于纯 URI 行输入；YAML/JSON/Base64 等走 serverParsedNodes 真实预览）
const parsedNodes = computed(() => {
  if (isServerParseInput.value || isEditingRawNode.value) return [];
  if (!props.editingNode?.url) return [];
  const lines = props.editingNode.url
    .split('\n')
    .map((l) => cleanNodeUrl(l.trim()))
    .filter(Boolean);
  const existingNodes = props.isNew ? (dataStore.subscriptions || []).filter(isManualNodeEntry) : [];
  const reconciliation = props.isNew
    ? reconcileImportedManualNodes(
        existingNodes,
        lines.map((line) => {
          const explicit = hasExplicitNodeName(line);
          return {
            url: line,
            name: explicit ? extractNodeName(line) : undefined,
            hasExplicitName: explicit,
            item: { url: line, name: extractNodeName(line) },
          };
        }),
      )
    : null;
  const renameUrlSet = new Set((reconciliation?.renameUpdates || []).map((u) => u.url));
  const newUrlSet = new Set((reconciliation?.newItems || []).map((item) => cleanNodeUrl(item.url)));

  return lines.map((line, index) => {
    const protocol = getProtocol(line);
    const name = extractNodeName(line) || `${t('common.node')} ${index + 1}`;
    let status: 'new' | 'rename' | 'exists' = 'new';
    if (props.isNew && reconciliation) {
      if (renameUrlSet.has(line)) {
        status = 'rename';
      } else if (!newUrlSet.has(line)) {
        status = 'exists';
      }
    }
    return { line, protocol, name, index, status };
  });
});

const isMultiLine = computed(() => {
  if (isServerParseInput.value) return true;
  return props.isNew && parsedNodes.value.length > 1;
});

const validLineCount = computed(() =>
  isServerParseInput.value ? filteredServerParsedNodes.value.length : parsedNodes.value.length,
);

// 单行模式下的协议检测
const singleProtocol = computed(() => {
  if (isEditingRawNode.value && props.editingNode?.protocol) {
    return PROTOCOL_BADGE_MAP[props.editingNode.protocol.toLowerCase()] || {
      name: props.editingNode.protocol.toUpperCase(),
      color: 'slate',
    };
  }
  if (isMultiLine.value || !props.editingNode?.url) return null;
  return getProtocol(props.editingNode.url);
});

// 单行模式下的名称建议
const suggestedName = computed(() => {
  if (!props.isNew || isMultiLine.value || isServerParseInput.value || !props.editingNode?.url) return null;
  return extractNodeName(props.editingNode.url);
});

// 应用建议的名称
const applySuggestedName = () => {
  if (suggestedName.value && props.editingNode) {
    updateEditingNode({ name: suggestedName.value });
  }
};

const handleSaveAsLocalSubscription = async () => {
  if (!props.editingNode?.url?.trim() || isSavingAsLocalSub.value) return;
  isSavingAsLocalSub.value = true;
  try {
    const defaultName =
      props.editingNode.name?.trim() ||
      (fileNameHint.value ? fileNameHint.value.replace(/\.[^.]+$/, '') : '') ||
      t('subscriptions.localDefaultName');
    const tags = normalizeTagList(props.editingNode.tags);
    const res = await addSubscription(
      {
        id: generateSubscriptionId(),
        name: defaultName,
        url: '',
        sourceType: 'local',
        content: props.editingNode.url,
        enabled: true,
        autoUpdate: false,
        tags,
      },
      { skipInitialFetch: true },
    );
    if (res.ok) {
      const createdId = res.data?.id;
      const targetProfileIds = editingNodeTargetProfileIds.value;
      if (createdId && targetProfileIds.length > 0) {
        await appendResourcesToProfiles(dataStore, targetProfileIds, 'subscriptions', [createdId]);
      }
      showToast(t('manualNodes.savedAsLocalSubSuccess', { name: defaultName }), 'success');
      emit('update:show', false);
    }
  } finally {
    isSavingAsLocalSub.value = false;
  }
};

const commitServerParsedNodes = async (): Promise<boolean> => {
  const chosen = filteredServerParsedNodes.value;
  if (chosen.length === 0) {
    showToast(t('manualNodes.serverPreviewEmpty'), 'warning');
    return false;
  }
  let targetTags = normalizeTagList(props.editingNode?.tags);
  if (targetTags.length === 0) {
    const autoTag = buildAutoTagName();
    targetTags = autoTag ? [autoTag] : [];
    updateEditingNode({ tags: targetTags });
  }

  const existingManualNodes = (dataStore.subscriptions || []).filter(isManualNodeEntry);
  const candidateEntries = chosen.map((node) => {
    const cleanedUrl = cleanNodeUrl(String(node.url || '').trim());
    const isRaw = Boolean(node.rawFormat && node.rawConfig && Object.keys(node.rawConfig).length > 0);
    const nodeName = String(node.name || (cleanedUrl ? extractNodeName(cleanedUrl) : '') || t('bulkImport.unnamed')).trim();
    const item = applyItemTags(
      {
        id: generateNodeId(),
        name: nodeName,
        url: cleanedUrl,
        enabled: true,
        status: 'unchecked',
        colorTag: null as string | null,
        exclude: '',
        customUserAgent: '',
        notes: '',
        tags: [] as string[],
        protocol: node.protocol || 'unknown',
        ...(node.server ? { server: node.server } : {}),
        ...(node.port ? { port: node.port } : {}),
        ...(node.dialerProxy ? { dialerProxy: node.dialerProxy } : {}),
        ...(isRaw
          ? {
              rawFormat: node.rawFormat,
              rawConfig: node.rawConfig,
              isManualNode: true,
            }
          : /^https?:\/\//i.test(cleanedUrl)
            ? { isManualNode: true }
            : {}),
      },
      targetTags,
    );
    return {
      url: cleanedUrl,
      name: nodeName,
      hasExplicitName: cleanedUrl ? hasExplicitNodeName(cleanedUrl) : Boolean(nodeName),
      rawFormat: node.rawFormat,
      rawConfig: node.rawConfig,
      item,
    };
  });

  const { newItems, renameUpdates, duplicateCount } = reconcileImportedManualNodes(existingManualNodes, candidateEntries);
  const targetProfileIds = editingNodeTargetProfileIds.value;
  let hasFailure = false;
  const parts: string[] = [];

  if (newItems.length > 0) {
    const outcome = await addNodesFromBulk(newItems, targetTags);
    if (outcome && typeof outcome === 'object' && 'ok' in outcome && !outcome.ok) {
      hasFailure = true;
    } else {
      parts.push(t('bulkImport.importedNodes', { count: newItems.length }));
      if (targetProfileIds.length > 0) {
        const createdNodes =
          outcome && typeof outcome === 'object' && 'data' in outcome && Array.isArray(outcome.data)
            ? outcome.data
            : newItems;
        const createdIds = createdNodes.map((n) => n?.id).filter((id): id is string => Boolean(id));
        const assignRes = await appendResourcesToProfiles(dataStore, targetProfileIds, 'manualNodes', createdIds);
        if (assignRes.failedCount > 0) hasFailure = true;
      }
    }
  }
  if (renameUpdates.length > 0) {
    const renamePayload = renameUpdates.map(({ id, name, url }) => ({ id, name, url }));
    const renameOutcome = await batchRenameNodes(renamePayload, { silent: true });
    if (renameOutcome && typeof renameOutcome === 'object' && 'ok' in renameOutcome && !renameOutcome.ok) {
      hasFailure = true;
    } else {
      parts.push(t('bulkImport.renamedNodes', { count: renamePayload.length }));
    }
  }

  if (parts.length > 0) {
    const msg = parts.join(' ');
    showToast(
      duplicateCount > 0 ? `${msg} (${t('bulkImport.skippedDuplicates', { count: duplicateCount })})` : msg,
      hasFailure ? 'warning' : 'success',
    );
  } else if (!hasFailure && duplicateCount > 0) {
    showToast(t('bulkImport.allDuplicates', { count: duplicateCount }), 'info');
  } else if (!hasFailure) {
    showToast(t('bulkImport.noValidLinks'), 'warning');
  }
  return !hasFailure;
};

const handleConfirm = async () => {
  // 编辑原生 Clash / Sing-Box 配置节点：解析回 rawConfig 并提交
  if (isEditingRawNode.value && props.editingNode) {
    rawConfigError.value = '';
    let parsedObj: unknown;
    try {
      if (props.editingNode.rawFormat === 'clash') {
        parsedObj = yaml.load(rawConfigText.value);
      } else {
        parsedObj = JSON.parse(rawConfigText.value);
      }
    } catch (err: unknown) {
      rawConfigError.value = extractErrorMessage(err, t('manualNodes.rawConfigParseError'));
      return;
    }
    if (!parsedObj || typeof parsedObj !== 'object' || Array.isArray(parsedObj) || Object.keys(parsedObj).length === 0) {
      rawConfigError.value = t('manualNodes.rawConfigMustBeObject');
      return;
    }
    const nextRaw = parsedObj as Record<string, unknown>;
    const desiredName =
      props.editingNode.name?.trim() ||
      String(props.editingNode.rawFormat === 'clash' ? nextRaw.name || '' : nextRaw.tag || '').trim();
    if (desiredName) {
      if (props.editingNode.rawFormat === 'clash') {
        nextRaw.name = desiredName;
      } else {
        nextRaw.tag = desiredName;
      }
    }
    updateEditingNode({
      rawConfig: nextRaw,
      ...(desiredName ? { name: desiredName } : {}),
    });
    emit('confirm');
    return;
  }

  // 新增模式下粘贴/上传 YAML / JSON / Base64 / Surge / QX：优先使用真实后端解析结果
  const rawUrl = (props.editingNode?.url || '').trim();
  const isSingleClientConfig = props.isNew && !isServerParseInput.value && !isMultiLine.value && isClientProxyConfigLine(rawUrl);

  if (props.isNew && props.editingNode && isServerParseInput.value) {
    if (isImportingBulk.value) return;
    isImportingBulk.value = true;
    try {
      if (serverParsedNodes.value.length === 0) {
        await runServerPreview(props.editingNode.url);
      }
      const ok = await commitServerParsedNodes();
      if (ok) {
        emit('update:show', false);
      }
    } finally {
      isImportingBulk.value = false;
    }
    return;
  }

  if (props.isNew && props.editingNode && isMultiLine.value) {
    let targetTags = normalizeTagList(props.editingNode.tags);
    if (targetTags.length === 0) {
      const autoTag = buildAutoTagName();
      targetTags = autoTag ? [autoTag] : [];
      updateEditingNode({ tags: targetTags });
    }
    if (isImportingBulk.value) return;
    isImportingBulk.value = true;
    try {
      const ok = await handleBulkImport(props.editingNode.url, targetTags, {
        preferHttpProxyNodes: true,
        targetProfileIds: editingNodeTargetProfileIds.value,
      });
      if (ok !== false) {
        emit('update:show', false);
      }
    } finally {
      isImportingBulk.value = false;
    }
    return;
  }

  // 单行模式下检测 Surge/Quantumult X 配置格式并交由后端转换，再对节点链接做导入前清洗
  if (!isMultiLine.value && props.editingNode?.url) {
    const patch: Partial<ManualNodeItem> = {
      url: props.editingNode.url,
    };
    if (isSingleClientConfig) {
      if (isImportingBulk.value) return;
      isImportingBulk.value = true;
      try {
        const parsed = await parseSubscriptionContent(rawUrl);
        const nodes = parsed?.data?.nodes;
        if (parsed?.success && Array.isArray(nodes) && nodes.length === 1 && nodes[0]?.url) {
          patch.url = nodes[0].url;
          if (!props.editingNode.name && nodes[0].name) {
            patch.name = nodes[0].name;
          }
        }
      } catch (err: unknown) {
        console.error('[manual node edit] 客户端配置后端解析失败，保留原输入:', err);
      } finally {
        isImportingBulk.value = false;
      }
    }
    patch.url = cleanNodeUrl(patch.url || '');
    updateEditingNode(patch);
  }

  emit('confirm');
};
</script>

<template>
  <Dialog v-if="editingNode" :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-center gap-3">
          <Link2 class="h-5 w-5 text-fg-muted shrink-0" />
          <div>
            <DialogTitle>
              {{ isNew ? t('manualNodes.addTitle') : t('manualNodes.editTitle') }}
            </DialogTitle>
            <p v-if="!(isNew && isMultiLine)" class="mt-0.5 text-xs text-fg-muted">
              {{ t('manualNodes.modalDescription') }}
            </p>
            <p v-if="isNew && isMultiLine" class="text-xs text-fg-muted mt-0.5 font-medium flex items-center gap-1.5">
              <Loader2 v-if="isParsingPreview" class="h-3 w-3 animate-spin text-fg-muted" />
              <span v-else class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
              {{
                isParsingPreview
                  ? t('manualNodes.serverPreviewLoading')
                  : t('manualNodes.validLinksDetected', { count: validLineCount })
              }}
            </p>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-5">
          <RecordConflictBanner
            :conflict="conflict"
            :is-saving="isSaving"
            @reload="emit('reload-conflict')"
            @force-save="emit('force-save-conflict')"
          />
          <!-- 名称和颜色标签 - 两栏布局 -->
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <!-- 节点名称 -->
            <div class="relative">
              <div class="flex flex-col">
                <label class="text-xs font-semibold text-fg-muted mb-1.5" for="node-name">
                  {{ t('manualNodes.nameOptional') }}
                </label>
                <div class="relative group">
                  <div
                    class="pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3 text-fg-subtle transition-colors group-focus-within:text-fg-muted"
                  >
                    <Tag class="h-4 w-4" />
                  </div>
                  <Input
                    id="node-name"
                    :model-value="editingNode.name"
                    :placeholder="t('manualNodes.namePlaceholderOptional')"
                    class="pl-9"
                    @blur="nameFocused = false"
                    @focus="nameFocused = true"
                    @update:model-value="updateEditingNode({ name: String($event ?? '') })"
                  />
                </div>

                <!-- 名称建议 -->
                <div v-if="suggestedName && !editingNode.name" class="mt-1.5 flex items-center gap-1.5">
                  <span class="text-xs text-fg-subtle">{{ t('manualNodes.suggestion') }}</span>
                  <button
                    class="text-xs text-fg-muted hover:text-fg font-medium flex items-center gap-1 hover:underline transition-colors"
                    @click="applySuggestedName"
                  >
                    {{ suggestedName }}
                    <ArrowRightCircle class="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </div>

            <!-- 标签选择 -->
            <div class="relative">
              <div class="flex flex-col">
                <label class="text-xs font-semibold text-fg-muted mb-1.5" for="node-tags">
                  {{ t('manualNodes.tagsOptional') }}
                </label>
                <TagInput
                  :model-value="editingNode.tags"
                  :placeholder="t('manualNodes.tagsPlaceholder')"
                  :suggestions="tags"
                  @update:model-value="updateEditingNode({ tags: $event })"
                />
              </div>
            </div>
          </div>

          <ProfileAssignSelector
            v-if="isNew"
            v-model="editingNodeTargetProfileIds"
            :hint="t('manualNodes.assignProfilesHint')"
            :label="t('manualNodes.assignProfilesLabel')"
          />

          <!-- 节点链接 -->
          <div class="relative group">
            <!-- [文件导入推荐] 新增节点时，优先引导用户直接上传文件自动识别。
                           选中的文件会写入编辑框，复用既有的多行预览 + 批量导入流程。 -->
            <div
              v-if="isNew"
              class="mb-3 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between rounded-md border border-line bg-transparent px-3 py-2.5"
            >
              <div class="flex items-center gap-2 text-xs text-fg-muted">
                <CloudUpload class="h-4 w-4 shrink-0 text-fg-muted" />
                <span>{{ t('manualNodes.fileImportHint') }}</span>
              </div>
              <div class="flex items-center gap-3 shrink-0">
                <button class="text-xs font-semibold text-fg hover:underline" type="button" @click="openFilePicker">
                  {{ t('manualNodes.fileImportPick') }}
                </button>
                <span
                  v-if="fileNameHint"
                  :title="fileNameHint"
                  class="font-mono text-xs text-fg-subtle max-w-40 truncate"
                >
                  {{ fileNameHint }}
                </span>
              </div>
            </div>

            <!-- 编辑原生 Clash/Sing-Box 配置节点 -->
            <template v-if="isEditingRawNode">
              <div class="mb-2 flex items-center justify-between text-xs text-fg-muted">
                <span>
                  {{
                    editingNode.rawFormat === 'clash'
                      ? t('manualNodes.rawConfigEditClashHint')
                      : t('manualNodes.rawConfigEditSingboxHint')
                  }}
                </span>
                <span class="font-mono uppercase px-1.5 py-0.5 rounded border border-line text-fg">
                  {{ editingNode.rawFormat }}
                </span>
              </div>
              <LineNumberTextarea
                id="node-raw-config"
                v-model="rawConfigText"
                :rows="12"
              />
              <p v-if="rawConfigError" class="mt-1.5 text-xs text-red-500">{{ rawConfigError }}</p>
            </template>

            <LineNumberTextarea
              v-else
              id="node-url"
              :model-value="editingNode.url"
              :placeholder="t('manualNodes.urlPlaceholder')"
              :rows="8"
              textarea-class="pr-20"
              @input="$emit('input-url', $event)"
              @update:model-value="updateEditingNode({ url: $event })"
            >
              <template #overlay>
                <!-- 协议检测徽章 - 显示在右上角 -->
                <div
                  v-if="singleProtocol && !isMultiLine"
                  class="absolute right-3 top-3 z-10 px-2 py-0.5 rounded-md bg-surface border border-line"
                >
                  <span class="font-mono text-xs font-semibold text-fg uppercase">
                    {{ singleProtocol.name }}
                  </span>
                </div>
              </template>
            </LineNumberTextarea>
          </div>

          <!-- 后端真实解析预览（Clash YAML / Sing-Box JSON / Base64 / Surge / QX） -->
          <div v-if="isNew && isServerParseInput" class="space-y-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <ClipboardList class="h-4 w-4 text-fg-muted" />
                <h4 class="text-xs font-semibold text-fg-muted">{{ t('manualNodes.importPreview') }}</h4>
                <span
                  v-if="serverDetectedFormat"
                  class="font-mono text-xs px-1.5 py-0.5 rounded border border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                >
                  {{ FORMAT_LABELS[serverDetectedFormat] || serverDetectedFormat }}
                </span>
              </div>
              <div class="flex items-center gap-2">
                <span v-if="isParsingPreview" class="flex items-center gap-1.5 text-xs text-fg-muted">
                  <Loader2 class="h-3.5 w-3.5 animate-spin" />
                  {{ t('manualNodes.serverPreviewLoading') }}
                </span>
                <span v-else class="font-mono text-xs text-fg-muted">
                  {{ t('manualNodes.nodeCountPreview', { count: filteredServerParsedNodes.length }) }}
                </span>
              </div>
            </div>

            <!-- 协议筛选标签（可点击勾选/取消） -->
            <div v-if="serverProtocolStats.length > 0" class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="stat in serverProtocolStats"
                :key="stat.protocol"
                :class="
                  enabledServerProtocols.has(stat.protocol)
                    ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                    : 'border-line bg-transparent text-fg-subtle line-through'
                "
                class="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-xs transition-colors cursor-pointer"
                type="button"
                @click="toggleServerProtocol(stat.protocol)"
              >
                <span class="uppercase font-semibold">{{ PROTOCOL_BADGE_MAP[stat.protocol]?.name || stat.protocol }}</span>
                <span>({{ stat.count }})</span>
              </button>
            </div>

            <!-- 建议存为本地订阅（大配置文件更清爽） -->
            <div
              v-if="serverParsedNodes.length > 0"
              class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-inset/60 px-3 py-2 text-xs"
            >
              <div class="flex items-center gap-2 text-fg-muted">
                <FileText class="h-3.5 w-3.5 shrink-0" />
                <span>{{ t('manualNodes.saveAsLocalSubHint') }}</span>
              </div>
              <Button
                :disabled="isSavingAsLocalSub || isParsingPreview"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleSaveAsLocalSubscription"
              >
                <Loader2 v-if="isSavingAsLocalSub" class="h-3 w-3 animate-spin" />
                <span>{{ t('manualNodes.saveAsLocalSubAction') }}</span>
              </Button>
            </div>

            <p v-if="serverParseError" class="text-xs text-red-500">{{ serverParseError }}</p>

            <div
              v-if="filteredServerParsedNodes.length > 0"
              class="max-h-48 overflow-y-auto rounded-md border border-line bg-inset divide-y divide-line-subtle"
            >
              <div
                v-for="(node, idx) in filteredServerParsedNodes.slice(0, 50)"
                :key="`${node.protocol}-${node.name}-${idx}`"
                class="flex items-center gap-3 px-3 py-2"
              >
                <span class="font-mono text-xs text-fg-subtle w-6 text-right">{{ idx + 1 }}</span>
                <span
                  class="font-mono text-xs font-semibold uppercase px-1.5 py-0.5 rounded-md border border-line bg-transparent text-fg-muted shrink-0"
                >
                  {{ PROTOCOL_BADGE_MAP[String(node.protocol || '').toLowerCase()]?.name || node.protocol || '?' }}
                </span>
                <span class="text-xs text-fg truncate flex-1">{{ node.name }}</span>
                <span
                  v-if="node.rawFormat"
                  class="font-mono text-xs px-1.5 py-0.5 rounded border border-sky-500/30 bg-sky-500/10 text-status-info shrink-0"
                >
                  {{ node.rawFormat === 'clash' ? 'Mihomo' : 'Sing-Box' }}
                </span>
              </div>
              <div
                v-if="filteredServerParsedNodes.length > 50"
                class="px-3 py-2 text-center font-mono text-xs text-fg-subtle bg-transparent"
              >
                {{ t('manualNodes.moreNodes', { count: filteredServerParsedNodes.length - 50 }) }}
              </div>
            </div>
          </div>

          <!-- 批量导入预览（纯 URI 行） -->
          <div v-else-if="isMultiLine && parsedNodes.length > 0" class="space-y-2">
            <div class="flex items-center justify-between">
              <h4 class="text-xs font-semibold text-fg-muted flex items-center gap-2">
                <ClipboardList class="h-4 w-4 text-fg-muted" />
                {{ t('manualNodes.importPreview') }}
              </h4>
              <span class="font-mono text-xs text-fg-muted">
                {{ t('manualNodes.nodeCountPreview', { count: parsedNodes.length }) }}
              </span>
            </div>
            <div class="max-h-48 overflow-y-auto rounded-md border border-line bg-inset divide-y divide-line-subtle">
              <div v-for="(node, idx) in parsedNodes.slice(0, 10)" :key="idx" class="flex items-center gap-3 px-3 py-2">
                <span class="font-mono text-xs text-fg-subtle w-5 text-right">{{ Number(idx) + 1 }}</span>
                <span
                  v-if="node.protocol"
                  class="font-mono text-xs font-semibold uppercase px-1.5 py-0.5 rounded-md border border-line bg-transparent text-fg-muted shrink-0"
                >
                  {{ node.protocol.name }}
                </span>
                <span
                  v-else
                  class="font-mono text-xs text-fg-subtle px-1.5 py-0.5 rounded-md border border-line bg-transparent shrink-0"
                >
                  {{ t('manualNodes.unknownProtocol') }}
                </span>
                <span class="text-xs text-fg truncate flex-1">
                  {{ node.name }}
                </span>
                <span
                  v-if="node.status === 'rename'"
                  class="font-mono text-xs px-1.5 py-0.5 rounded-md border border-sky-500/40 bg-sky-500/10 text-status-info shrink-0"
                >
                  {{ t('manualNodes.importStatusRename') }}
                </span>
                <span
                  v-else-if="node.status === 'exists'"
                  class="font-mono text-xs px-1.5 py-0.5 rounded-md border border-line bg-transparent text-fg-subtle shrink-0"
                >
                  {{ t('manualNodes.importStatusExists') }}
                </span>
              </div>
              <div
                v-if="parsedNodes.length > 10"
                class="px-3 py-2 text-center font-mono text-xs text-fg-subtle bg-transparent"
              >
                {{ t('manualNodes.moreNodes', { count: parsedNodes.length - 10 }) }}
              </div>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="Boolean(isSaving) || isImportingBulk || isReadingFile || isParsingPreview || isSavingAsLocalSub || (isNew && isServerParseInput && filteredServerParsedNodes.length === 0)"
          type="button"
          variant="primary"
          @click="handleConfirm"
        >
          <Loader2 v-if="Boolean(isSaving) || isImportingBulk" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('actions.confirm') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<style scoped>
/* 移除 textarea 默认样式 */
textarea:focus {
  outline: none;
}
</style>
