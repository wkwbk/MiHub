<script lang="ts" setup>
import { computed } from 'vue';
import * as yaml from 'js-yaml';
import type { ClientCompatibilityItem, NodeIR } from '@/core/types.js';
import { Copy, Gauge, Globe, Info, Zap } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import type { PingResult } from '@/composables/useNodeProbe.js';
import NodeDisplayCard from '@/components/nodes/NodeDisplayCard.vue';
import { Switch } from '@/components/ui/switch/index.js';
import { openContextMenu } from '@/composables/useContextMenu.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useToastStore } from '@/stores/useToastStore.js';

interface PreviewNodeItem {
  url: string;
  name?: string;
  protocol?: string;
  region?: string;
  server?: string;
  port?: number | string;
  rawFormat?: string;
  rawConfig?: Record<string, unknown>;
  clientCompat?: readonly ClientCompatibilityItem[];
  dialerProxy?: string;
  enabled?: boolean;
  ir?: NodeIR;

  [key: string]: unknown;
}

const getPreviewNodeKey = (node: PreviewNodeItem | null | undefined): string => {
  if (!node) return '';
  return String(node.url || '').trim() || String(node.name || '').trim();
};

const getPreviewCopyText = (node: PreviewNodeItem): string => {
  const url = String(node.url || '').trim();
  if (url) return url;
  if (node.rawFormat && node.rawConfig && typeof node.rawConfig === 'object') {
    if (node.rawFormat === 'clash') {
      try {
        return yaml.dump(node.rawConfig, { lineWidth: -1, noRefs: true }).trim();
      } catch {
        return JSON.stringify(node.rawConfig, null, 2);
      }
    }
    return JSON.stringify(node.rawConfig, null, 2);
  }
  return '';
};

interface ParsedNodeInfo {
  name?: string;
  server?: string;
  port?: number | string;
  protocol?: string;
  region?: string;
}

const { t } = useI18n();
const { showToast } = useToastStore();

const props = withDefaults(
  defineProps<{
    nodes?: PreviewNodeItem[];
    parseNodeInfo: (node: PreviewNodeItem) => ParsedNodeInfo;
    selectionMode?: boolean;
    selectedUrls?: Set<string>;
    showNodeSwitch?: boolean;
    allowPing?: boolean;
    hasProbeCores?: boolean;
    nodeEnabledMap?: Record<string, boolean>;
    nodePingMap?: Record<string, PingResult>;
    nodeInspectMap?: Record<string, NodeInspectInfo>;
  }>(),
  {
    nodes: () => [],
    selectionMode: false,
    selectedUrls: () => new Set<string>(),
    showNodeSwitch: false,
    allowPing: false,
    hasProbeCores: false,
    nodeEnabledMap: () => ({}),
    nodePingMap: () => ({}),
    nodeInspectMap: () => ({}),
  },
);

const emit = defineEmits<{
  detail: [node: PreviewNodeItem];
  'toggle-select': [url: string];
  'toggle-enabled': [node: PreviewNodeItem, enabled: boolean];
  ping: [node: PreviewNodeItem];
  inspect: [node: PreviewNodeItem];
  'speed-test': [node: PreviewNodeItem];
  'filter-protocol': [protocol: string];
  'filter-region': [region: string];
}>();

const rows = computed(() =>
  (props.nodes || []).map((node, index) => {
    const key = getPreviewNodeKey(node);
    return {
      node,
      key,
      index,
      info: props.parseNodeInfo(node),
      ping: key ? props.nodePingMap[key] || undefined : undefined,
      inspect: key ? props.nodeInspectMap[key] || null : null,
      enabled: (key ? props.nodeEnabledMap[key] : undefined) ?? node.enabled !== false,
    };
  }),
);

function handleCardContextMenu(event: MouseEvent, row: (typeof rows.value)[number]): void {
  if (props.selectionMode) return;
  const isLoading = row.ping?.status === 'loading';
  const items: Parameters<typeof openContextMenu>[1] = [];

  if (props.allowPing) {
    items.push({
      label: t('actions.checkNode'),
      icon: Zap,
      disabled: isLoading,
      action: () => emit('ping', row.node),
    });
    if (props.hasProbeCores) {
      items.push({
        label: t('actions.speedTest'),
        icon: Gauge,
        disabled: isLoading,
        action: () => emit('speed-test', row.node),
      });
    }
    items.push({
      label: t('actions.refreshEntryIp'),
      icon: Globe,
      disabled: isLoading || !row.node.url,
      action: () => emit('inspect', row.node),
    });
    items.push({ type: 'separator' });
  }

  items.push(
    {
      label: t('actions.viewDetail'),
      icon: Info,
      action: () => emit('detail', row.node),
    },
    {
      label: t('actions.copyLink'),
      icon: Copy,
      disabled: !getPreviewCopyText(row.node),
      action: async () => {
        const text = getPreviewCopyText(row.node);
        if (!text) return;
        const ok = await copyTextToClipboard(text);
        showToast(ok ? t('notices.copied') : t('notices.copyFailed'), ok ? 'success' : 'error');
      },
    },
  );

  openContextMenu(event, items);
}
</script>

<template>
  <div class="min-h-0 flex-1 pt-1">
    <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 auto-rows-fr gap-3.5">
      <NodeDisplayCard
        v-for="row in rows"
        :key="`${row.key}_${row.index}`"
        :enabled="!showNodeSwitch || row.enabled"
        flat
        :fallback-region="row.info.region"
        :host="row.info.server"
        :inspect-info="row.inspect"
        :interactive-badges="{ protocol: true, country: false, region: true, network: false, tag: false }"
        :is-selected="Boolean(row.key && selectedUrls.has(row.key))"
        :is-selection-mode="selectionMode"
        :name="row.info.name"
        :ping-result="row.ping"
        :port="row.info.port"
        :protocol="row.info.protocol"
        :raw-config="row.node.rawConfig"
        :raw-format="row.node.rawFormat"
        :client-compat="row.node.clientCompat"
        :url="row.node.url || ''"
        test-id-prefix="preview-node"
        @contextmenu="(event) => handleCardContextMenu(event, row)"
        @filter-protocol="emit('filter-protocol', String(row.node.protocol || row.info.protocol || $event))"
        @filter-region="emit('filter-region', $event)"
        @toggle-select="row.key && emit('toggle-select', row.key)"
      >
        <template #actions>
          <div
            class="flex shrink-0 items-center gap-0.5 transition-opacity duration-150 md:opacity-55 md:group-hover:opacity-100 md:focus-within:opacity-100"
          >
            <button
              v-if="allowPing"
              :aria-label="t('nodePreview.testSingleNode')"
              :class="{ 'animate-pulse text-fg': row.ping?.status === 'loading' }"
              :disabled="row.ping?.status === 'loading'"
              :title="t('nodePreview.testSingleNode')"
              class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
              type="button"
              @click.stop="emit('ping', row.node)"
            >
              <Zap class="h-3.5 w-3.5" />
            </button>
            <button
              :aria-label="t('actions.viewDetail')"
              :title="t('actions.viewDetail')"
              class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
              type="button"
              @click.stop="emit('detail', row.node)"
            >
              <Info class="h-3.5 w-3.5" />
            </button>
          </div>
          <div v-if="showNodeSwitch" class="flex h-7 shrink-0 items-center pl-0.5" @click.stop>
            <Switch :model-value="row.enabled" @update:model-value="(val) => emit('toggle-enabled', row.node, val)" />
          </div>
        </template>
      </NodeDisplayCard>
    </div>
  </div>
</template>
