<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Loader2, Wifi, WifiOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentBalancer } from '@/lib/agent-api.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { BALANCER_STRATEGY_OPTIONS, BLURRED_IP_CLASS, getPublicHostText, splitCommaList } from '../constants.js';
import type { BalancerSpec, GlobalOutboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingBalancer: BalancerSpec | null;
  workers: WorkerInfo[];
  globalOutbounds: GlobalOutboundSpec[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const saving = ref(false);

const form = reactive({
  enabled: true,
  tag: '',
  remark: '',
  strategy: 'leastPing' as BalancerSpec['strategy'],
  selectorText: '',
  fallbackTag: 'direct',
  applyAllWorkers: true,
  workerIds: [] as string[],
});

const NO_FALLBACK_VALUE = '__none__';

const strategyOptions = computed(() =>
  BALANCER_STRATEGY_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'random'
        ? t('agents.modals.balancer.strategyRandom')
        : opt.value === 'roundRobin'
          ? t('agents.modals.balancer.strategyRoundRobin')
          : opt.value === 'leastPing'
            ? t('agents.modals.balancer.strategyLeastPing')
            : opt.value === 'leastLoad'
              ? t('agents.modals.balancer.strategyLeastLoad')
              : opt.label,
  })),
);

const fallbackOptions = computed(() => {
  const opts = [
    { value: '', label: t('agents.modals.balancer.fallbackNone') },
    { value: 'direct', label: t('agents.modals.balancer.fallbackDirect') },
    { value: 'blocked', label: t('agents.modals.balancer.fallbackBlocked') },
  ];
  for (const ob of props.globalOutbounds) {
    if (ob.tag !== form.tag.trim()) {
      opts.push({ value: ob.tag, label: `${ob.tag} (${ob.protocol})` });
    }
  }
  return opts;
});

function initForm() {
  const b = props.editingBalancer;
  if (b) {
    form.enabled = b.enabled !== false;
    form.tag = b.tag || '';
    form.remark = b.remark || '';
    form.strategy = b.strategy || 'random';
    form.selectorText = (b.selector || []).join(', ');
    form.fallbackTag = b.fallbackTag || '';
    form.applyAllWorkers = Boolean(b.applyAllWorkers);
    form.workerIds = [...(b.workerIds || [])];
    return;
  }
  form.enabled = true;
  form.tag = '';
  form.remark = '';
  form.strategy = 'leastPing';
  form.selectorText = '';
  form.fallbackTag = 'direct';
  form.applyAllWorkers = true;
  form.workerIds = [];
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
  { immediate: true },
);

function appendSelectorTag(tag: string) {
  const list = splitCommaList(form.selectorText);
  if (!list.includes(tag)) {
    list.push(tag);
    form.selectorText = list.join(', ');
  }
}

function toggleWorker(id: string) {
  if (form.workerIds.includes(id)) {
    form.workerIds = form.workerIds.filter((x) => x !== id);
  } else {
    form.workerIds = [...form.workerIds, id];
  }
}

async function submitBalancer() {
  const selector = splitCommaList(form.selectorText);
  if (!form.tag.trim()) {
    emit('flash', t('agents.modals.balancer.tagRequired'), true);
    return;
  }
  if (selector.length === 0) {
    emit('flash', t('agents.modals.balancer.selectorRequired'), true);
    return;
  }
  saving.value = true;
  try {
    const editId = props.editingBalancer?.id;
    const res = await saveAgentBalancer<{ success: boolean; error?: string }>(editId, {
      enabled: form.enabled,
      tag: form.tag.trim(),
      remark: form.remark.trim(),
      strategy: form.strategy,
      selector,
      fallbackTag: form.fallbackTag.trim(),
      applyAllWorkers: form.applyAllWorkers,
      workerIds: form.applyAllWorkers ? [] : form.workerIds,
    });
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? t('agents.modals.balancer.updated') : t('agents.modals.balancer.created'));
    } else {
      emit('flash', res.error || t('agents.modals.balancer.saveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                editingBalancer
                  ? t('agents.modals.balancer.editTitle', { tag: editingBalancer.tag })
                  : t('agents.modals.balancer.createTitle')
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.balancer.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <div class="space-y-3.5">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.balancer.enabledStatus') }}</span>
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="form.enabled" />
                <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                  t('agents.modals.balancer.enableThis')
                }}</span>
              </label>
            </div>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.balancer.balancerTag') }}</span>
              <input
                v-model="form.tag"
                :placeholder="t('agents.modals.balancer.tagPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.balancer.remark') }}</span>
              <input
                v-model="form.remark"
                :placeholder="t('agents.modals.balancer.remarkPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.balancer.strategy') }}</span>
              <Select
                :model-value="form.strategy"
                @update:model-value="
                  (val) => {
                    form.strategy = String(val) as typeof form.strategy;
                  }
                "
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in strategyOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </label>

            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">{{ t('agents.modals.balancer.selectorPrefix') }}</span>
              <div class="space-y-1.5">
                <input
                  v-model="form.selectorText"
                  :placeholder="t('agents.modals.balancer.selectorPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <div v-if="globalOutbounds.length > 0" class="flex flex-wrap items-center gap-1.5">
                  <span class="text-[11px] text-fg-muted">{{ t('agents.modals.balancer.quickFillExisting') }}</span>
                  <Badge
                    v-for="ob in globalOutbounds"
                    :key="ob.id"
                    as="button"
                    class="font-mono"
                    interactive
                    size="md"
                    variant="muted"
                    @click="appendSelectorTag(ob.tag)"
                  >
                    + {{ ob.tag }}
                  </Badge>
                </div>
              </div>
            </div>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.balancer.fallbackOnUnavailable') }}</span>
              <Select
                :model-value="form.fallbackTag || NO_FALLBACK_VALUE"
                @update:model-value="
                  (val) => {
                    form.fallbackTag = val === NO_FALLBACK_VALUE ? '' : String(val ?? '');
                  }
                "
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="opt in fallbackOptions"
                    :key="opt.value || NO_FALLBACK_VALUE"
                    :value="opt.value || NO_FALLBACK_VALUE"
                  >
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </label>
          </div>

          <div class="space-y-2.5">
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-1.5 min-w-0">
                <div class="font-medium text-fg">{{ t('agents.modals.balancer.applyAllWorkers') }}</div>
                <SettingHelpTip :content="t('agents.modals.balancer.applyAllHint')" />
              </div>
              <Switch v-model="form.applyAllWorkers" :aria-label="t('agents.modals.balancer.applyAllAria')" />
            </div>

            <ScrollArea
              v-if="!form.applyAllWorkers"
              class="max-h-40"
              content-class="grid grid-cols-1 sm:grid-cols-2 gap-2"
            >
              <label
                v-for="wk in workers"
                :key="wk.id"
                :class="
                  form.workerIds.includes(wk.id)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
                class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <Checkbox :model-value="form.workerIds.includes(wk.id)" @update:model-value="toggleWorker(wk.id)" />
                  <Wifi
                    v-if="wk.online"
                    :title="t('agents.telemetry.online')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                  />
                  <WifiOff
                    v-else
                    :title="t('agents.telemetry.offline')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-fg-muted shrink-0"
                  />
                  <CountryFlag :code="wk.region" size="xs" />
                  <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="font-medium truncate">{{
                    wk.name
                  }}</span>
                </div>
                <span
                  :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                  class="font-mono text-[11px] text-fg-muted shrink-0"
                >
                  {{ getPublicHostText(wk.publicHost) }}
                </span>
              </label>
            </ScrollArea>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.balancer.cancel') }}
        </Button>
        <Button :disabled="saving" type="button" variant="default" @click="submitBalancer">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? t('agents.modals.balancer.saving') : t('agents.modals.balancer.saveAndSync') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
