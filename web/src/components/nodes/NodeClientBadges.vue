<script lang="ts" setup>
import { computed } from 'vue';
import type { ClientCompatibilityItem } from '@/core/types.js';
import { Badge } from '@/components/ui/badge/index.js';
import { useI18n } from '@/i18n/index.js';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { bindElementRef } from '@/utils/template-ref.js';

const props = withDefaults(
  defineProps<{
    clients?: readonly ClientCompatibilityItem[];
    compact?: boolean;
  }>(),
  {
    clients: () => [],
    compact: false,
  },
);

const { t } = useI18n();

const clientItems = computed(() => (Array.isArray(props.clients) ? props.clients : []));

const { scrollRef, scrollFadeClass, updateScrollFade } = useHorizontalScrollFade({
  enabled: () => props.compact,
  deps: () => clientItems.value.length,
});
const setScrollRef = bindElementRef(scrollRef);

const getTooltip = (client: ClientCompatibilityItem): string => {
  if (client.supported) {
    return t('clientCompat.supportedTooltip', { client: client.label });
  }
  const reason = client.reasonKey ? t(client.reasonKey, client.reasonParams || {}) : '';
  return t('clientCompat.unsupportedTooltip', {
    client: client.label,
    reason,
  });
};
</script>

<template>
  <div
    v-if="clientItems.length > 0"
    :ref="setScrollRef"
    :class="compact ? ['flex-nowrap overflow-x-auto no-scrollbar', scrollFadeClass] : 'flex-wrap'"
    class="flex min-w-0 items-center gap-1"
    data-testid="node-client-compatibility"
    @scroll.passive="updateScrollFade"
  >
    <Badge
      v-for="client in clientItems"
      :key="client.id"
      :class="[
        compact ? 'px-1.5 shrink-0 whitespace-nowrap' : 'h-auto py-0.5 px-1.5 leading-tight',
        client.supported
          ? 'border-emerald-500/25 bg-emerald-500/8 text-emerald-700 dark:text-emerald-300'
          : 'border-transparent bg-transparent text-fg-subtle/70 line-through decoration-fg-subtle/50',
      ]"
      :data-supported="String(client.supported)"
      :data-testid="`client-badge-${client.id}`"
      :title="getTooltip(client)"
      class="font-mono font-normal"
      size="sm"
      variant="ghost"
    >
      <span
        :class="client.supported ? 'bg-emerald-500' : 'bg-fg-subtle/50'"
        class="h-1 w-1 rounded-full shrink-0"
      ></span>
      <span>{{ client.label }}</span>
    </Badge>
  </div>
</template>
