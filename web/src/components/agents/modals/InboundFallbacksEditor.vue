<script setup lang="ts">
import { ArrowDown, ArrowUp, Plus, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import type { FallbackSpec } from '../types.js';

const props = defineProps<{
  modelValue: FallbackSpec[];
}>();

const emit = defineEmits<{
  'update:modelValue': [value: FallbackSpec[]];
}>();

const { t } = useI18n();

function addRow() {
  emit('update:modelValue', [...props.modelValue, { name: '', alpn: '', path: '', dest: '127.0.0.1:8080', xver: 0 }]);
}

function removeRow(index: number) {
  emit(
    'update:modelValue',
    props.modelValue.filter((_, idx) => idx !== index),
  );
}

function moveRow(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= props.modelValue.length) return;
  const copy = [...props.modelValue];
  const [item] = copy.splice(index, 1);
  copy.splice(target, 0, item);
  emit('update:modelValue', copy);
}

function updateRow(index: number, patch: Partial<FallbackSpec>) {
  const copy = props.modelValue.map((row, idx) => (idx === index ? { ...row, ...patch } : row));
  emit('update:modelValue', copy);
}
</script>

<template>
  <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2.5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div>
        <div class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.fallbacksTitle') }}</div>
        <div class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.fallbacksDesc') }}</div>
      </div>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line bg-transparent text-xs font-medium text-fg hover:border-line-strong hover:bg-hover transition-colors"
        @click="addRow"
      >
        <Plus class="h-3.5 w-3.5" />
        {{ t('agents.modals.inboundEditor.addFallback') }}
      </button>
    </div>

    <div v-if="modelValue.length === 0" class="text-[11px] text-fg-muted py-1">
      {{ t('agents.modals.inboundEditor.fallbacksEmpty') }}
    </div>

    <div v-else class="space-y-2">
      <div
        v-for="(row, idx) in modelValue"
        :key="idx"
        class="rounded-md border border-line bg-elevated-card p-2.5 space-y-2"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="text-[11px] font-medium text-fg-muted">{{ t('agents.modals.inboundEditor.fallbackRuleIndex', { index: idx + 1 }) }}</span>
          <div class="flex items-center gap-1">
            <button
              type="button"
              :disabled="idx === 0"
              class="p-1 rounded border border-line text-fg-muted hover:bg-hover disabled:opacity-40"
              :title="t('agents.modals.inboundEditor.moveUp')"
              @click="moveRow(idx, -1)"
            >
              <ArrowUp class="h-3 w-3" />
            </button>
            <button
              type="button"
              :disabled="idx === modelValue.length - 1"
              class="p-1 rounded border border-line text-fg-muted hover:bg-hover disabled:opacity-40"
              :title="t('agents.modals.inboundEditor.moveDown')"
              @click="moveRow(idx, 1)"
            >
              <ArrowDown class="h-3 w-3" />
            </button>
            <button
              type="button"
              class="p-1 rounded border border-line text-status-danger hover:bg-status-danger-bg"
              :title="t('agents.modals.inboundEditor.deleteAction')"
              @click="removeRow(idx)"
            >
              <Trash2 class="h-3 w-3" />
            </button>
          </div>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-5 gap-2">
          <input
            :value="row.name || ''"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.fallbackSniPlaceholder')"
            class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
            @input="updateRow(idx, { name: ($event.target as HTMLInputElement).value })"
          />
          <input
            :value="row.alpn || ''"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.fallbackAlpnPlaceholder')"
            class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
            @input="updateRow(idx, { alpn: ($event.target as HTMLInputElement).value })"
          />
          <input
            :value="row.path || ''"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.fallbackPathPlaceholder')"
            class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
            @input="updateRow(idx, { path: ($event.target as HTMLInputElement).value })"
          />
          <input
            :value="row.dest"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.fallbackDestPlaceholder')"
            class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
            @input="updateRow(idx, { dest: ($event.target as HTMLInputElement).value })"
          />
          <input
            :value="row.xver ?? 0"
            type="number"
            min="0"
            max="2"
            placeholder="xver (0-2)"
            class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
            @input="updateRow(idx, { xver: Number(($event.target as HTMLInputElement).value) || 0 })"
          />
        </div>
      </div>
    </div>
  </div>
</template>
