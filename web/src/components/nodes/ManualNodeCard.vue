<script lang="ts" setup>
import { computed } from 'vue';
import * as yaml from 'js-yaml';
import { Copy, Gauge, Globe, Info, Pencil, Trash2, Zap } from '@lucide/vue';
import { getItemTags } from '@/utils/tags.js';
import type { NodeInspectInfo } from '@/composables/manual-nodes/filters.js';
import type { PingResult } from '@/composables/useNodeProbe.js';
import type { StoreResourceItem } from '@/queries/useAppDataQueries.js';
import { useI18n } from '@/i18n/index.js';
import { openContextMenu } from '@/composables/useContextMenu.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useToastStore } from '@/stores/useToastStore.js';
import NodeDisplayCard from '@/components/nodes/NodeDisplayCard.vue';

const props = withDefaults(
  defineProps<{
    node: StoreResourceItem;
    isSelectionMode?: boolean;
    isSelected?: boolean;
    pingResult?: PingResult;
    isPinging?: boolean;
    hasProbeCores?: boolean;
    inspectInfo?: NodeInspectInfo | null;
  }>(),
  {
    isSelectionMode: false,
    isSelected: false,
    pingResult: undefined,
    isPinging: false,
    hasProbeCores: false,
    inspectInfo: null,
  },
);

const emit = defineEmits<{
  delete: [];
  edit: [];
  detail: [];
  inspect: [];
  'speed-test': [];
  'toggle-select': [];
  'filter-tag': [tag: string];
  'filter-protocol': [protocol: string];
  'filter-country': [countryCode: string];
  'filter-network': [networkType: string];
  ping: [];
}>();
const { t } = useI18n();
const { showToast } = useToastStore();

const nodeTags = computed(() => getItemTags(props.node));
const hasRawConfig = computed(() =>
  Boolean(props.node?.rawFormat && props.node?.rawConfig && typeof props.node.rawConfig === 'object'),
);

function getCopyableText(): string {
  const url = String(props.node?.url || '').trim();
  if (url) return url;
  if (!hasRawConfig.value || !props.node?.rawConfig) return '';
  if (props.node.rawFormat === 'clash') {
    try {
      return yaml.dump(props.node.rawConfig, { lineWidth: -1, noRefs: true }).trim();
    } catch {
      return JSON.stringify(props.node.rawConfig, null, 2);
    }
  }
  return JSON.stringify(props.node.rawConfig, null, 2);
}

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode) return;
  const baseItems: Parameters<typeof openContextMenu>[1] = [
    {
      label: t('actions.checkNode'),
      icon: Zap,
      disabled: props.isPinging,
      action: () => emit('ping'),
    },
    ...(props.hasProbeCores
      ? [
          {
            label: t('actions.speedTest'),
            icon: Gauge,
            disabled: props.isPinging,
            action: () => emit('speed-test'),
          },
        ]
      : []),
    {
      label: t('actions.refreshEntryIp'),
      icon: Globe,
      disabled: props.isPinging || !props.node?.url,
      action: () => emit('inspect'),
    },
    { type: 'separator' },
    {
      label: t('actions.viewDetail'),
      icon: Info,
      action: () => emit('detail'),
    },
    {
      label: t('actions.copyLink'),
      icon: Copy,
      disabled: !props.node?.url && !hasRawConfig.value,
      action: async () => {
        const text = getCopyableText();
        if (!text) return;
        const ok = await copyTextToClipboard(text);
        showToast(ok ? t('notices.copied') : t('notices.copyFailed'), ok ? 'success' : 'error');
      },
    },
    {
      label: t('actions.edit'),
      icon: Pencil,
      action: () => emit('edit'),
    },
    { type: 'separator' },
    {
      label: t('actions.delete'),
      icon: Trash2,
      destructive: true,
      action: () => emit('delete'),
    },
  ];
  openContextMenu(event, baseItems);
}
</script>

<template>
  <NodeDisplayCard
    :enabled="node.enabled !== false"
    :host="node.server"
    :inspect-info="inspectInfo"
    :is-selected="isSelected"
    :is-selection-mode="isSelectionMode"
    :name="node.name"
    :ping-result="pingResult"
    :port="node.port"
    :protocol="node.protocol"
    :raw-config="node.rawConfig"
    :raw-format="node.rawFormat"
    :client-compat="node.clientCompat"
    :tags="nodeTags"
    :url="node.url || ''"
    test-id-prefix="manual-node"
    @contextmenu="handleCardContextMenu"
    @filter-country="emit('filter-country', $event)"
    @filter-network="emit('filter-network', $event)"
    @filter-protocol="emit('filter-protocol', $event)"
    @filter-tag="emit('filter-tag', $event)"
    @toggle-select="emit('toggle-select')"
  >
    <template #actions>
      <div
        class="flex shrink-0 items-center gap-0.5 transition-opacity duration-150 md:opacity-55 md:group-hover:opacity-100 md:focus-within:opacity-100"
      >
        <button
          :aria-label="t('actions.ping')"
          :class="{ 'animate-pulse text-fg': isPinging }"
          :disabled="isPinging"
          :title="t('actions.ping')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          type="button"
          @click.stop="emit('ping')"
        >
          <Zap class="h-3.5 w-3.5" />
        </button>
        <button
          :aria-label="t('actions.viewDetail')"
          :title="t('actions.viewDetail')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          type="button"
          @click.stop="emit('detail')"
        >
          <Info class="h-3.5 w-3.5" />
        </button>
        <button
          :aria-label="t('actions.edit')"
          :title="t('actions.edit')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          type="button"
          @click.stop="emit('edit')"
        >
          <Pencil class="h-3.5 w-3.5" />
        </button>
        <button
          :aria-label="t('actions.delete')"
          :title="t('actions.delete')"
          class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger"
          type="button"
          @click.stop="emit('delete')"
        >
          <Trash2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </template>
  </NodeDisplayCard>
</template>
