<script lang="ts" setup>
import { Loader2, Square, Zap } from '@lucide/vue';
import type { NodeProbePreset } from '@/composables/useNodeProbe.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();

withDefaults(
  defineProps<{
    preset: NodeProbePreset;
    isProbing?: boolean;
    progress?: { done: number; total: number };
    disabled?: boolean;
    isAgentUnavailable?: boolean;
    selectTestId?: string;
    runTestId?: string;
    stopTestId?: string;
  }>(),
  {
    isProbing: false,
    progress: () => ({ done: 0, total: 0 }),
    disabled: false,
    isAgentUnavailable: false,
    selectTestId: 'probe-preset-select',
    runTestId: 'node-check-btn',
    stopTestId: 'stop-probe-btn',
  },
);

const emit = defineEmits<{
  'update:preset': [preset: NodeProbePreset];
  run: [];
  stop: [];
}>();
</script>

<template>
  <div class="inline-flex items-center gap-2 shrink-0">
    <Select
      :disabled="isProbing"
      :model-value="preset"
      @update:model-value="emit('update:preset', $event as NodeProbePreset)"
    >
      <SelectTrigger :data-testid="selectTestId" class="h-8 w-auto min-w-26 bg-surface text-xs" size="sm">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="inspect">{{ t('manualNodes.probePresetInspectShort') }}</SelectItem>
        <SelectItem value="tcping">{{ t('manualNodes.probePresetTcpingShort') }}</SelectItem>
        <SelectItem :disabled="isAgentUnavailable" value="standard">
          {{ t('manualNodes.probePresetStandardShort') }}
        </SelectItem>
        <SelectItem :disabled="isAgentUnavailable" value="speed">
          {{ t('manualNodes.probePresetSpeedShort') }}
        </SelectItem>
      </SelectContent>
    </Select>

    <button
      :data-testid="runTestId"
      :disabled="isProbing || disabled"
      class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-line bg-surface text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:bg-surface shadow-none cursor-pointer"
      type="button"
      @click="emit('run')"
    >
      <Loader2 v-if="isProbing" aria-hidden="true" class="h-3.5 w-3.5 shrink-0 animate-spin text-emerald-500" />
      <Zap v-else aria-hidden="true" class="h-3.5 w-3.5 shrink-0 text-emerald-500" stroke-width="1.75" />
      <span>{{
        isProbing
          ? progress.total > 0
            ? t('nodePreview.testingProgress', { done: progress.done, total: progress.total })
            : t('manualNodes.pingInProgress')
          : t('actions.nodeCheck')
      }}</span>
    </button>

    <button
      v-if="isProbing"
      :data-testid="stopTestId"
      class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line bg-surface text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg shadow-none cursor-pointer"
      type="button"
      @click="emit('stop')"
    >
      <Square aria-hidden="true" class="h-3 w-3 fill-current" />
      <span>{{ t('nodePreview.stopTesting') }}</span>
    </button>
  </div>
</template>
