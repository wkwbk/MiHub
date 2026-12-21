<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ArrowRight, Loader2, RefreshCw, Search, X } from '@lucide/vue';
import type { OperatorRule, OperatorTraceResult } from '@/core/types.js';
import { previewOperators } from '@/lib/api/resources.js';
import { useI18n } from '@/i18n/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    title?: string;
    profileId?: string;
    profile?: Record<string, unknown>;
    subscriptionId?: string;
    operators?: OperatorRule[];
  }>(),
  {
    title: '',
    profileId: '',
    profile: undefined,
    subscriptionId: '',
    operators: () => [],
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const { t } = useI18n();

const isLoading = ref(false);
const errorMsg = ref('');
const trace = ref<OperatorTraceResult | null>(null);
const activeTab = ref<'kept' | 'changed' | 'removed'>('kept');
const search = ref('');

const stepTypeLabel = (type: string) => {
  switch (type) {
    case 'filter':
      return t('operators.filter');
    case 'rename':
      return t('operators.rename');
    case 'sort':
      return t('operators.sort');
    case 'dedup':
      return t('operators.dedup');
    case 'set-property':
      return t('operators.setProperty');
    case 'resolve-domain':
      return t('operators.resolveDomain');
    default:
      return type;
  }
};

const reasonLabel = (reason: string) => {
  switch (reason) {
    case 'deduped':
      return t('operators.diffReasonDeduped');
    case 'unresolved':
      return t('operators.diffReasonUnresolved');
    default:
      return t('operators.diffReasonFiltered');
  }
};

const runPreview = async () => {
  if (isLoading.value) return;
  isLoading.value = true;
  errorMsg.value = '';
  try {
    const res = await previewOperators({
      ...(props.profileId ? { profileId: props.profileId } : {}),
      ...(props.profile ? { profile: props.profile } : {}),
      ...(props.subscriptionId ? { subscriptionId: props.subscriptionId } : {}),
      operators: (props.operators || []) as unknown as Array<Record<string, unknown>>,
    });
    if (!res) {
      errorMsg.value = t('operators.diffPreviewFailed');
      trace.value = null;
      return;
    }
    trace.value = res;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : t('operators.diffPreviewFailed');
    trace.value = null;
  } finally {
    isLoading.value = false;
  }
};

watch(
  () => props.show,
  (open) => {
    if (open) {
      search.value = '';
      activeTab.value = 'kept';
      void runPreview();
    }
  },
  { immediate: true },
);

const queryLower = computed(() => search.value.trim().toLowerCase());

const filteredKept = computed(() => {
  const list = trace.value?.kept || [];
  const base = activeTab.value === 'changed' ? list.filter((it) => it.renamed || it.propertyChanged) : list;
  const q = queryLower.value;
  if (!q) return base;
  return base.filter(
    (it) =>
      it.originalName.toLowerCase().includes(q) ||
      it.finalName.toLowerCase().includes(q) ||
      it.finalServer.toLowerCase().includes(q) ||
      it.protocol.toLowerCase().includes(q),
  );
});

const filteredRemoved = computed(() => {
  const list = trace.value?.removed || [];
  const q = queryLower.value;
  if (!q) return list;
  return list.filter(
    (it) =>
      it.originalName.toLowerCase().includes(q) ||
      it.server.toLowerCase().includes(q) ||
      it.protocol.toLowerCase().includes(q),
  );
});

const changedCount = computed(
  () => (trace.value?.kept || []).filter((it) => it.renamed || it.propertyChanged).length,
);
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div>
            <DialogTitle>{{ title || t('operators.diffPreviewTitle') }}</DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">{{ t('operators.diffPreviewSubtitle') }}</p>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <Button :disabled="isLoading" class="h-8" size="sm" type="button" variant="outline" @click="runPreview">
              <RefreshCw :class="{ 'animate-spin': isLoading }" class="h-3.5 w-3.5" />
              {{ t('operators.diffRerun') }}
            </Button>
            <button
              :aria-label="t('common.close')"
              class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-subtle hover:text-fg hover:bg-hover hover:border-line-strong transition-colors cursor-pointer"
              data-testid="diff-close-btn"
              type="button"
              @click="emit('update:show', false)"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5 space-y-4">
        <div v-if="isLoading" class="flex items-center justify-center gap-2 py-12 text-xs text-fg-muted">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>{{ t('operators.diffLoading') }}</span>
        </div>

        <div
          v-else-if="errorMsg"
          class="rounded-md border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-500"
        >
          {{ errorMsg }}
        </div>

        <template v-else-if="trace">
          <!-- Summary strip -->
          <div class="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <div class="rounded-md border border-line bg-inset/40 px-3 py-2">
              <div class="text-xs text-fg-muted">{{ t('operators.diffNodeCount') }}</div>
              <div class="mt-0.5 inline-flex items-center gap-1.5 font-mono text-sm font-semibold text-fg">
                <span>{{ trace.beforeCount }}</span>
                <ArrowRight class="h-3.5 w-3.5 text-fg-subtle" />
                <span>{{ trace.afterCount }}</span>
              </div>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3 py-2">
              <div class="text-xs text-fg-muted">{{ t('operators.diffRenamed') }}</div>
              <div class="mt-0.5 font-mono text-sm font-semibold text-fg">{{ trace.renamedCount }}</div>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3 py-2">
              <div class="text-xs text-fg-muted">{{ t('operators.diffModified') }}</div>
              <div class="mt-0.5 font-mono text-sm font-semibold text-fg">{{ trace.modifiedCount }}</div>
            </div>
            <div class="rounded-md border border-line bg-inset/40 px-3 py-2">
              <div class="text-xs text-fg-muted">{{ t('operators.diffRemoved') }}</div>
              <div
                :class="trace.removedCount > 0 ? 'text-rose-500' : 'text-fg'"
                class="mt-0.5 font-mono text-sm font-semibold"
                data-testid="diff-removed-count"
              >
                {{ trace.removedCount }}
              </div>
            </div>
          </div>

          <!-- Step funnel -->
          <div v-if="trace.steps.length > 0" class="flex flex-wrap gap-1.5">
            <span
              v-for="step in trace.steps"
              :key="step.stepIndex"
              :class="step.enabled ? 'border-line bg-surface text-fg' : 'border-line/60 bg-inset/30 text-fg-subtle'"
              class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs"
            >
              <span class="rounded bg-inset px-1 py-0.5 font-mono text-[11px] leading-none text-fg-subtle">{{
                step.stepIndex + 1
              }}</span>
              <span>{{ stepTypeLabel(step.type) }}</span>
              <span v-if="step.enabled" class="inline-flex items-center gap-1 font-mono text-fg-muted">
                <span>{{ step.beforeCount }}</span>
                <ArrowRight class="h-3 w-3 text-fg-subtle" />
                <span>{{ step.afterCount }}</span>
                <template v-if="step.removedCount > 0"> (-{{ step.removedCount }})</template>
              </span>
              <span v-else>{{ t('operators.paused') }}</span>
            </span>
          </div>

          <!-- Filter tabs & search -->
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="inline-flex rounded-md border border-line bg-inset p-0.5 text-xs">
              <button
                :class="activeTab === 'kept' ? 'bg-surface text-fg font-medium' : 'text-fg-muted hover:text-fg'"
                class="rounded px-2.5 py-1 cursor-pointer transition-colors"
                data-testid="diff-tab-kept"
                type="button"
                @click="activeTab = 'kept'"
              >
                {{ t('operators.diffTabKept', { count: trace.afterCount }) }}
              </button>
              <button
                :class="activeTab === 'changed' ? 'bg-surface text-fg font-medium' : 'text-fg-muted hover:text-fg'"
                class="rounded px-2.5 py-1 cursor-pointer transition-colors"
                data-testid="diff-tab-changed"
                type="button"
                @click="activeTab = 'changed'"
              >
                {{ t('operators.diffTabChanged', { count: changedCount }) }}
              </button>
              <button
                :class="activeTab === 'removed' ? 'bg-surface text-fg font-medium' : 'text-fg-muted hover:text-fg'"
                class="rounded px-2.5 py-1 cursor-pointer transition-colors"
                data-testid="diff-tab-removed"
                type="button"
                @click="activeTab = 'removed'"
              >
                {{ t('operators.diffTabRemoved', { count: trace.removedCount }) }}
              </button>
            </div>

            <div class="relative w-full sm:w-56">
              <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-fg-subtle" />
              <input
                v-model="search"
                :placeholder="t('operators.diffSearchPlaceholder')"
                class="h-8 w-full rounded-md border border-line bg-inset pl-8 pr-2.5 text-xs text-fg outline-none focus:border-line-strong"
                type="text"
              />
            </div>
          </div>

          <!-- Kept / Changed list -->
          <div v-if="activeTab !== 'removed'" class="divide-y divide-line rounded-md border border-line">
            <div v-if="filteredKept.length === 0" class="py-8 text-center text-xs text-fg-muted">
              {{ t('operators.diffEmpty') }}
            </div>
            <div
              v-for="item in filteredKept"
              :key="`${item.originalIndex}-${item.finalIndex}`"
              class="flex flex-col gap-1 px-3 py-2 text-xs sm:flex-row sm:items-center sm:justify-between"
            >
              <div class="min-w-0 flex-1 space-y-0.5">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[10px] uppercase text-fg-muted">
                    {{ item.protocol }}
                  </span>
                  <template v-if="item.renamed">
                    <span class="truncate text-fg-muted line-through">{{ item.originalName }}</span>
                    <ArrowRight class="h-3 w-3 shrink-0 text-fg-subtle" />
                    <span class="truncate font-medium text-emerald-600 dark:text-emerald-400">{{ item.finalName }}</span>
                  </template>
                  <span v-else class="truncate text-fg">{{ item.finalName }}</span>
                </div>
                <div class="flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-fg-subtle">
                  <template v-if="item.originalServer !== item.finalServer">
                    <span class="line-through">{{ item.originalServer }}:{{ item.port }}</span>
                    <ArrowRight class="h-3 w-3 shrink-0" />
                    <span class="text-sky-600 dark:text-sky-400">{{ item.finalServer }}:{{ item.port }}</span>
                  </template>
                  <span v-else>{{ item.finalServer }}:{{ item.port }}</span>
                </div>
              </div>

              <div v-if="item.changedProps && item.changedProps.length > 0" class="flex flex-wrap gap-1 shrink-0">
                <span
                  v-for="prop in item.changedProps"
                  :key="prop"
                  class="rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10px] text-sky-600 dark:text-sky-300"
                >
                  {{ prop }}
                </span>
              </div>
            </div>
          </div>

          <!-- Removed list -->
          <div v-else class="divide-y divide-line rounded-md border border-line">
            <div v-if="filteredRemoved.length === 0" class="py-8 text-center text-xs text-fg-muted">
              {{ t('operators.diffEmpty') }}
            </div>
            <div
              v-for="item in filteredRemoved"
              :key="`${item.originalIndex}-${item.stepIndex}`"
              class="flex flex-col gap-1 px-3 py-2 text-xs sm:flex-row sm:items-center sm:justify-between"
            >
              <div class="min-w-0 flex-1 space-y-0.5">
                <div class="flex items-center gap-1.5">
                  <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[10px] uppercase text-fg-muted">
                    {{ item.protocol }}
                  </span>
                  <span class="truncate text-fg-muted line-through">{{ item.originalName }}</span>
                </div>
                <div class="font-mono text-[11px] text-fg-subtle">{{ item.server }}:{{ item.port }}</div>
              </div>
              <span
                class="inline-flex shrink-0 items-center rounded border border-rose-500/30 bg-rose-500/10 px-2 py-0.5 font-mono text-[11px] text-rose-500"
              >
                #{{ item.stepIndex + 1 }} {{ reasonLabel(item.reason) }}
              </span>
            </div>
          </div>
        </template>
      </div>
    </DialogContent>
  </Dialog>
</template>
