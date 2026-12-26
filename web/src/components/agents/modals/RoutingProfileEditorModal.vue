<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { ArrowDown, ArrowRight, ArrowUp, Check, Loader2, Pencil, Plus, Trash2, Wifi, WifiOff, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentRoutingProfile } from '@/lib/agent-api.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSection,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import {
  BLURRED_IP_CLASS,
  getPublicHostText,
  ROUTING_QUICK_DOMAINS,
  ROUTING_QUICK_IPS,
  splitCommaList,
} from '../constants.js';
import type {
  BalancerSpec,
  GlobalOutboundSpec,
  InboundSpec,
  OutboundSpec,
  RoutingProfileSpec,
  RoutingRuleSpec,
  WorkerInfo,
} from '../types.js';

const props = defineProps<{
  show: boolean;
  editingProfile: RoutingProfileSpec | null;
  cloningProfile?: RoutingProfileSpec | null;
  workers: WorkerInfo[];
  globalOutbounds: GlobalOutboundSpec[];
  balancers?: BalancerSpec[];
  inbounds?: InboundSpec[];
  outboundsByWorker?: Record<string, OutboundSpec[]>;
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const activeTab = ref<'basic' | 'rules'>('basic');
const saving = ref(false);
const editingRuleIndex = ref<number | null>(null);

const form = reactive({
  name: '',
  description: '',
  enabled: true,
  priority: 100,
  applyAllWorkers: true,
  workerIds: [] as string[],
  rules: [] as RoutingRuleSpec[],
});

const draftRule = reactive({
  remark: '',
  inboundTag: '',
  domain: '',
  ip: '',
  port: '',
  network: '',
  protocol: '',
  target: 'blocked',
});

const applicableWorkerIds = computed(() => {
  if (form.applyAllWorkers) {
    return props.workers.map((w) => w.id);
  }
  return form.workerIds;
});

const workerNameById = computed(() => {
  const map = new Map<string, string>();
  for (const w of props.workers) {
    map.set(w.id, w.name || w.id);
  }
  return map;
});

const availableInboundTags = computed(() => {
  const allowed = new Set(applicableWorkerIds.value);
  const seen = new Set<string>();
  const tags: string[] = [];
  for (const ib of props.inbounds || []) {
    if (allowed.size > 0 && !allowed.has(ib.workerId)) continue;
    const tag = ib.tag?.trim();
    if (!tag || seen.has(tag)) continue;
    seen.add(tag);
    tags.push(tag);
  }
  return tags;
});

const outboundTagOptions = computed(() => {
  const opts = [
    { value: 'direct', label: t('agents.modals.routingProfile.targetDirect') },
    { value: 'blocked', label: t('agents.modals.routingProfile.targetBlocked') },
  ];
  const seen = new Set<string>(['direct', 'blocked']);
  for (const b of props.balancers || []) {
    if (!b.tag?.trim()) continue;
    const val = `balancer:${b.tag}`;
    seen.add(val);
    opts.push({
      value: val,
      label: `balancer:${b.tag} (${b.strategy}${b.remark ? ` · ${b.remark}` : ''})`,
    });
  }
  for (const gob of props.globalOutbounds) {
    if (!gob.tag?.trim() || seen.has(gob.tag)) continue;
    seen.add(gob.tag);
    opts.push({
      value: gob.tag,
      label: `${gob.tag} (${gob.protocol}${gob.remark ? ` · ${gob.remark}` : ''})`,
    });
  }
  const byWorker = props.outboundsByWorker || {};
  for (const wid of applicableWorkerIds.value) {
    const list = byWorker[wid] || [];
    const wName = workerNameById.value.get(wid) || wid;
    for (const ob of list) {
      const tag = ob.tag?.trim();
      if (!tag || seen.has(tag)) continue;
      seen.add(tag);
      opts.push({
        value: tag,
        label: `${tag} (${ob.protocol} · ${t('agents.modals.routingProfile.localOutboundTagLabel', { worker: wName })})`,
      });
    }
  }
  const curTarget = draftRule.target?.trim();
  if (curTarget && !seen.has(curTarget)) {
    opts.push({ value: curTarget, label: curTarget });
  }
  return opts;
});

function cloneRules(rules: RoutingRuleSpec[]): RoutingRuleSpec[] {
  return rules.map((r) => ({
    ...r,
    domain: r.domain ? [...r.domain] : undefined,
    ip: r.ip ? [...r.ip] : undefined,
    inboundTag: r.inboundTag ? [...r.inboundTag] : undefined,
    protocol: r.protocol ? [...r.protocol] : undefined,
  }));
}

function resetDraftRule() {
  editingRuleIndex.value = null;
  draftRule.remark = '';
  draftRule.inboundTag = '';
  draftRule.domain = '';
  draftRule.ip = '';
  draftRule.port = '';
  draftRule.network = '';
  draftRule.protocol = '';
  draftRule.target = 'blocked';
}

function initForm() {
  activeTab.value = 'basic';
  resetDraftRule();

  const src = props.editingProfile || props.cloningProfile;
  if (src) {
    const isClone = Boolean(!props.editingProfile && props.cloningProfile);
    form.name = isClone ? `${src.name}-copy` : src.name;
    form.description = src.description || '';
    form.enabled = src.enabled !== false;
    form.priority = src.priority || 100;
    form.applyAllWorkers = Boolean(src.applyAllWorkers);
    form.workerIds = [...(src.workerIds || [])];
    form.rules = cloneRules(src.rules || []);
    return;
  }

  form.name = '';
  form.description = '';
  form.enabled = true;
  form.priority = 100;
  form.applyAllWorkers = true;
  form.workerIds = [];
  form.rules = [];
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
  { immediate: true },
);

function toggleWorker(id: string) {
  if (form.workerIds.includes(id)) {
    form.workerIds = form.workerIds.filter((x) => x !== id);
  } else {
    form.workerIds = [...form.workerIds, id];
  }
}

function hasQuickTag(field: 'domain' | 'ip' | 'inboundTag', tag: string): boolean {
  return splitCommaList(draftRule[field]).includes(tag);
}

function formatQuickTagLabel(tag: string, prefix: string): string {
  return tag.startsWith(prefix) ? tag.slice(prefix.length) : tag;
}

function toggleQuickTag(field: 'domain' | 'ip' | 'inboundTag', tag: string) {
  const list = splitCommaList(draftRule[field]);
  const idx = list.indexOf(tag);
  if (idx >= 0) {
    list.splice(idx, 1);
  } else {
    list.push(tag);
  }
  draftRule[field] = list.join(', ');
}

function startEditRule(idx: number) {
  const rule = form.rules[idx];
  if (!rule) return;
  editingRuleIndex.value = idx;
  draftRule.remark = rule.remark || '';
  draftRule.inboundTag = (rule.inboundTag || []).join(', ');
  draftRule.domain = (rule.domain || []).join(', ');
  draftRule.ip = (rule.ip || []).join(', ');
  draftRule.port = rule.port || '';
  draftRule.network = rule.network || '';
  draftRule.protocol = (rule.protocol || []).join(', ');
  draftRule.target = rule.balancerTag ? `balancer:${rule.balancerTag}` : rule.outboundTag || 'direct';
}

function cancelEditRule() {
  resetDraftRule();
}

function addDraftRule() {
  const domains = splitCommaList(draftRule.domain);
  const ips = splitCommaList(draftRule.ip);
  const inboundTags = splitCommaList(draftRule.inboundTag);
  const protocols = splitCommaList(draftRule.protocol);
  const portExpr = draftRule.port.trim();
  const netExpr = draftRule.network.trim();
  if (
    domains.length === 0 &&
    ips.length === 0 &&
    inboundTags.length === 0 &&
    protocols.length === 0 &&
    !portExpr &&
    !netExpr
  ) {
    emit('flash', t('agents.modals.routingProfile.conditionRequired'), true);
    return;
  }
  const rawTarget = draftRule.target || 'direct';
  const isBalancer = rawTarget.startsWith('balancer:');
  const editIdx = editingRuleIndex.value;
  if (editIdx !== null && form.rules[editIdx]) {
    const prev = form.rules[editIdx];
    form.rules[editIdx] = {
      ...prev,
      remark: draftRule.remark.trim() || t('agents.modals.routingProfile.defaultRuleRemark', { index: editIdx + 1 }),
      inboundTag: inboundTags,
      domain: domains,
      ip: ips,
      port: portExpr || undefined,
      network: netExpr || undefined,
      protocol: protocols,
      outboundTag: isBalancer ? '' : rawTarget,
      balancerTag: isBalancer ? rawTarget.slice('balancer:'.length) : undefined,
    };
    resetDraftRule();
    return;
  }
  form.rules.push({
    id: `rt-${Date.now().toString(36)}-${form.rules.length + 1}`,
    remark:
      draftRule.remark.trim() || t('agents.modals.routingProfile.defaultRuleRemark', { index: form.rules.length + 1 }),
    enabled: true,
    type: 'field',
    inboundTag: inboundTags,
    domain: domains,
    ip: ips,
    port: portExpr || undefined,
    network: netExpr || undefined,
    protocol: protocols,
    outboundTag: isBalancer ? '' : rawTarget,
    balancerTag: isBalancer ? rawTarget.slice('balancer:'.length) : undefined,
  });
  resetDraftRule();
}

function moveRule(idx: number, delta: -1 | 1) {
  const target = idx + delta;
  if (target < 0 || target >= form.rules.length) return;
  const copy = [...form.rules];
  const [item] = copy.splice(idx, 1);
  copy.splice(target, 0, item);
  form.rules = copy;
  if (editingRuleIndex.value === idx) {
    editingRuleIndex.value = target;
  } else if (editingRuleIndex.value === target) {
    editingRuleIndex.value = idx;
  }
}

function removeRule(idx: number) {
  form.rules.splice(idx, 1);
  if (editingRuleIndex.value === idx) {
    resetDraftRule();
  } else if (editingRuleIndex.value !== null && editingRuleIndex.value > idx) {
    editingRuleIndex.value -= 1;
  }
}

async function submitProfile() {
  if (!form.name.trim()) {
    emit('flash', t('agents.modals.routingProfile.nameRequired'), true);
    activeTab.value = 'basic';
    return;
  }
  saving.value = true;
  try {
    const payload = {
      name: form.name.trim(),
      description: form.description.trim(),
      enabled: form.enabled,
      priority: Number(form.priority) || 100,
      applyAllWorkers: form.applyAllWorkers,
      workerIds: form.applyAllWorkers ? [] : form.workerIds,
      rules: form.rules,
    };
    const editId = props.editingProfile?.id;
    const res = await saveAgentRoutingProfile<{ success: boolean; error?: string }>(editId, payload);
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? t('agents.modals.routingProfile.updated') : t('agents.modals.routingProfile.created'));
    } else {
      emit('flash', res.error || t('agents.modals.routingProfile.saveFailed'), true);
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
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                editingProfile
                  ? t('agents.modals.routingProfile.editTitle', { name: editingProfile.name })
                  : cloningProfile
                    ? t('agents.modals.routingProfile.cloneTitle', { name: cloningProfile.name })
                    : t('agents.modals.routingProfile.createTitle')
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.routingProfile.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <!-- Site-wide segmented modal tabs -->
      <DialogSubheader>
        <Tabs
          :model-value="activeTab"
          @update:model-value="
            (val) => {
              activeTab = val as 'basic' | 'rules';
            }
          "
        >
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger value="basic" variant="modal">{{ t('agents.modals.routingProfile.tabBasic') }}</TabsTrigger>
            <TabsTrigger value="rules" variant="modal">
              {{ t('agents.modals.routingProfile.tabRules', { count: form.rules.length }) }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <!-- TAB: basic -->
          <template v-if="activeTab === 'basic'">
            <div class="space-y-3">
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.routingProfile.enabledStatus') }}</span>
                <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="form.enabled" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                    t('agents.modals.routingProfile.enableThis')
                  }}</span>
                </label>
              </div>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.routingProfile.nameLabel') }}</span>
                <input
                  v-model="form.name"
                  :placeholder="t('agents.modals.routingProfile.namePlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{
                  t('agents.modals.routingProfile.descriptionLabel')
                }}</span>
                <input
                  v-model="form.description"
                  :placeholder="t('agents.modals.routingProfile.descriptionPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <div class="flex items-center gap-1 sm:justify-end">
                  <span class="text-fg-muted">{{ t('agents.modals.routingProfile.priorityLabel') }}</span>
                  <SettingHelpTip :content="t('agents.modals.routingProfile.priorityHint')" />
                </div>
                <input
                  v-model.number="form.priority"
                  class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
                  step="1"
                  type="number"
                />
              </div>
            </div>

            <div class="space-y-3">
              <div class="flex items-center justify-between gap-3">
                <div class="flex items-center gap-1.5 min-w-0">
                  <div class="font-medium text-fg">{{ t('agents.modals.routingProfile.applyAllWorkers') }}</div>
                  <SettingHelpTip :content="t('agents.modals.routingProfile.applyAllHint')" />
                </div>
                <Switch v-model="form.applyAllWorkers" :aria-label="t('agents.modals.routingProfile.applyAllAria')" />
              </div>

              <div v-if="!form.applyAllWorkers" class="space-y-2">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="text-fg-muted">{{
                    t('agents.modals.routingProfile.selectWorkers', {
                      selected: form.workerIds.length,
                      total: workers.length,
                    })
                  }}</span>
                  <div class="flex items-center gap-1">
                    <Button size="xs" type="button" variant="ghost" @click="form.workerIds = workers.map((w) => w.id)">
                      {{ t('agents.modals.routingProfile.selectAll') }}
                    </Button>
                    <Button size="xs" type="button" variant="ghost" @click="form.workerIds = []">
                      {{ t('agents.modals.routingProfile.clear') }}
                    </Button>
                  </div>
                </div>
                <ScrollArea class="max-h-48" content-class="grid grid-cols-1 sm:grid-cols-2 gap-2">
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
                      <Checkbox
                        :model-value="form.workerIds.includes(wk.id)"
                        @update:model-value="toggleWorker(wk.id)"
                      />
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
          </template>

          <!-- TAB: rules -->
          <template v-else>
            <!-- Add / Edit Rule Box -->
            <DialogSection
              :title="
                editingRuleIndex !== null
                  ? t('agents.modals.routingProfile.editRuleTitle', { index: editingRuleIndex + 1 })
                  : t('agents.modals.routingProfile.addRuleTitle')
              "
              body-class="space-y-2.5"
            >
              <template v-if="editingRuleIndex !== null" #actions>
                <button
                  class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-line text-[11px] text-fg-muted hover:text-fg hover:border-line-strong"
                  data-testid="routing-rule-cancel-edit-btn"
                  type="button"
                  @click="cancelEditRule"
                >
                  <X class="h-3 w-3" />
                  {{ t('agents.modals.routingProfile.cancelEditRule') }}
                </button>
              </template>
              <div class="grid grid-cols-1 sm:grid-cols-12 gap-2">
                <input
                  v-model="draftRule.remark"
                  :placeholder="t('agents.modals.routingProfile.ruleRemarkPlaceholder')"
                  class="sm:col-span-5 h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <div class="sm:col-span-4 min-w-0">
                  <Select v-model="draftRule.target">
                    <SelectTrigger size="sm">
                      <span class="inline-flex items-center gap-1.5 min-w-0">
                        <ArrowRight class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                        <SelectValue class="truncate" />
                      </span>
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in outboundTagOptions" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <button
                  class="sm:col-span-3 inline-flex h-8 px-3 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
                  data-testid="routing-rule-submit-btn"
                  type="button"
                  @click="addDraftRule"
                >
                  <Check v-if="editingRuleIndex !== null" class="h-3.5 w-3.5" />
                  <Plus v-else class="h-3.5 w-3.5" />
                  {{
                    editingRuleIndex !== null
                      ? t('agents.modals.routingProfile.updateRuleAction')
                      : t('agents.modals.routingProfile.addRuleAction')
                  }}
                </button>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input
                  v-model="draftRule.domain"
                  :placeholder="t('agents.modals.routingProfile.domainPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="draftRule.ip"
                  :placeholder="t('agents.modals.routingProfile.ipPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="draftRule.protocol"
                  :placeholder="t('agents.modals.routingProfile.protoPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="draftRule.port"
                  :placeholder="t('agents.modals.routingProfile.portPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="draftRule.network"
                  :placeholder="t('agents.modals.routingProfile.networkPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
                <input
                  v-model="draftRule.inboundTag"
                  :placeholder="t('agents.modals.routingProfile.inboundTagPlaceholder')"
                  class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="routing-inbound-tag-input"
                  list="routing-inbound-tags-list"
                  type="text"
                />
              </div>
              <datalist v-if="availableInboundTags.length > 0" id="routing-inbound-tags-list">
                <option v-for="tag in availableInboundTags" :key="tag" :value="tag" />
              </datalist>
              <div class="border-t border-line-subtle pt-2.5 space-y-2">
                <div
                  v-if="availableInboundTags.length > 0"
                  class="grid grid-cols-1 sm:grid-cols-[4.5rem_1fr] items-start gap-y-1 sm:gap-x-2.5"
                >
                  <span class="text-[11px] leading-6 text-fg-subtle select-none truncate">
                    {{ t('agents.modals.routingProfile.quickInboundPrefix') }}
                  </span>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <FilterChip
                      v-for="tag in availableInboundTags"
                      :key="tag"
                      :active="hasQuickTag('inboundTag', tag)"
                      :title="tag"
                      class="font-mono text-[11px]"
                      data-testid="routing-quick-inbound-tag"
                      size="sm"
                      variant="subtle"
                      @click="toggleQuickTag('inboundTag', tag)"
                    >
                      {{ tag }}
                    </FilterChip>
                  </div>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-[4.5rem_1fr] items-start gap-y-1 sm:gap-x-2.5">
                  <span
                    :title="t('agents.modals.routingProfile.quickDomainPrefix')"
                    class="font-mono text-[11px] leading-6 text-fg-subtle select-none"
                  >
                    geosite:
                  </span>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <FilterChip
                      v-for="tag in ROUTING_QUICK_DOMAINS"
                      :key="tag"
                      :active="hasQuickTag('domain', tag)"
                      :title="tag"
                      class="font-mono text-[11px]"
                      data-testid="routing-quick-domain-tag"
                      size="sm"
                      variant="subtle"
                      @click="toggleQuickTag('domain', tag)"
                    >
                      {{ formatQuickTagLabel(tag, 'geosite:') }}
                    </FilterChip>
                  </div>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-[4.5rem_1fr] items-start gap-y-1 sm:gap-x-2.5">
                  <span
                    :title="t('agents.modals.routingProfile.quickIpPrefix')"
                    class="font-mono text-[11px] leading-6 text-fg-subtle select-none"
                  >
                    geoip:
                  </span>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <FilterChip
                      v-for="tag in ROUTING_QUICK_IPS"
                      :key="tag"
                      :active="hasQuickTag('ip', tag)"
                      :title="tag"
                      class="font-mono text-[11px]"
                      data-testid="routing-quick-ip-tag"
                      size="sm"
                      variant="subtle"
                      @click="toggleQuickTag('ip', tag)"
                    >
                      {{ formatQuickTagLabel(tag, 'geoip:') }}
                    </FilterChip>
                  </div>
                </div>
              </div>
            </DialogSection>

            <!-- Existing Rules Table -->
            <div v-if="form.rules.length === 0" class="p-6 text-center text-fg-muted">
              {{ t('agents.modals.routingProfile.emptyRules') }}
            </div>
            <div v-else class="bezel-section-raw">
              <ScrollArea class="max-h-64" horizontal>
                <table class="w-full min-w-[560px] table-fixed text-left text-xs border-collapse">
                  <thead>
                    <tr class="border-b border-line bg-inset/50 text-[11px] text-fg-muted">
                      <th class="w-16 py-2 px-2.5 font-medium whitespace-nowrap">
                        {{ t('agents.modals.routingProfile.colEnabled') }}
                      </th>
                      <th class="w-24 py-2 px-2.5 font-medium whitespace-nowrap">
                        {{ t('agents.modals.routingProfile.colRemark') }}
                      </th>
                      <th class="py-2 px-2.5 font-medium whitespace-nowrap">
                        {{ t('agents.modals.routingProfile.colMatch') }}
                      </th>
                      <th class="w-28 py-2 px-2.5 font-medium whitespace-nowrap">
                        {{ t('agents.modals.routingProfile.colTarget') }}
                      </th>
                      <th class="w-32 py-2 px-2.5 font-medium text-right whitespace-nowrap">
                        {{ t('agents.modals.routingProfile.colActions') }}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(r, idx) in form.rules"
                      :key="r.id || idx"
                      :class="editingRuleIndex === idx ? 'bg-active/50' : ''"
                      class="border-b border-line-subtle last:border-0"
                    >
                      <td class="py-2 px-2.5 align-middle">
                        <Switch
                          v-model="r.enabled"
                          :aria-label="t('agents.modals.routingProfile.enableRuleAria', { remark: r.remark || '' })"
                        />
                      </td>
                      <td :title="r.remark || r.id" class="py-2 px-2.5 font-medium text-fg truncate">
                        {{ r.remark || r.id }}
                      </td>
                      <td
                        class="py-2 px-2.5 font-mono text-[11px] text-fg-muted leading-relaxed [overflow-wrap:anywhere]"
                      >
                        <div class="flex flex-wrap gap-x-2 gap-y-0.5">
                          <span v-if="r.inboundTag?.length">in:[{{ r.inboundTag.join(', ') }}]</span>
                          <span v-if="r.domain?.length">domain:[{{ r.domain.join(', ') }}]</span>
                          <span v-if="r.ip?.length">ip:[{{ r.ip.join(', ') }}]</span>
                          <span v-if="r.port">port:[{{ r.port }}]</span>
                          <span v-if="r.network">net:[{{ r.network }}]</span>
                          <span v-if="r.protocol?.length">proto:[{{ r.protocol.join(', ') }}]</span>
                        </div>
                      </td>
                      <td
                        :title="r.balancerTag ? `balancer:${r.balancerTag}` : r.outboundTag"
                        class="py-2 px-2.5 font-mono font-medium text-fg truncate"
                      >
                        {{ r.balancerTag ? `balancer:${r.balancerTag}` : r.outboundTag }}
                      </td>
                      <td class="py-2 px-2.5 text-right whitespace-nowrap">
                        <div class="inline-flex items-center justify-end gap-1">
                          <button
                            :title="t('agents.modals.routingProfile.editRule')"
                            class="inline-flex h-6 w-6 items-center justify-center rounded-sm border border-line text-fg-muted hover:text-fg"
                            data-testid="routing-rule-edit-btn"
                            type="button"
                            @click="startEditRule(idx)"
                          >
                            <Pencil class="h-3 w-3" />
                          </button>
                          <button
                            :disabled="idx === 0"
                            :title="t('agents.modals.routingProfile.moveUp')"
                            class="inline-flex h-6 w-6 items-center justify-center rounded-sm border border-line text-fg-muted hover:text-fg disabled:opacity-40"
                            type="button"
                            @click="moveRule(idx, -1)"
                          >
                            <ArrowUp class="h-3 w-3" />
                          </button>
                          <button
                            :disabled="idx === form.rules.length - 1"
                            :title="t('agents.modals.routingProfile.moveDown')"
                            class="inline-flex h-6 w-6 items-center justify-center rounded-sm border border-line text-fg-muted hover:text-fg disabled:opacity-40"
                            type="button"
                            @click="moveRule(idx, 1)"
                          >
                            <ArrowDown class="h-3 w-3" />
                          </button>
                          <button
                            :title="t('agents.modals.routingProfile.removeRule')"
                            class="inline-flex h-6 w-6 items-center justify-center rounded-sm border border-line text-status-danger hover:bg-status-danger-bg"
                            type="button"
                            @click="removeRule(idx)"
                          >
                            <Trash2 class="h-3 w-3" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </ScrollArea>
            </div>
          </template>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.routingProfile.cancel') }}
        </Button>
        <Button :disabled="saving" type="button" variant="default" @click="submitProfile">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            saving ? t('agents.modals.routingProfile.saving') : t('agents.modals.routingProfile.saveAndSync')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
