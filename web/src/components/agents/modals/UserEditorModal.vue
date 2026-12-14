<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentXrayUuid, saveAgentUser } from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import DatePicker from '@/components/ui/DatePicker.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  BLURRED_IP_CLASS,
  BYTES_PER_GB,
  FLOW_OPTIONS,
  fromDatetimeLocal,
  getPublicHostText,
  INBOUND_PROTOCOL_OPTIONS,
  toDatetimeLocal,
} from '../constants.js';
import { coreCatalog } from './inbound-editor/coreCapabilities.js';
import type { InboundSpec, UserInboundScope, UserSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingUser: UserSpec | null;
  initialTab?: 'basic' | 'inbounds';
  workers: WorkerInfo[];
  inbounds: InboundSpec[];
  defaultInboundIds?: string[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [userId: string | undefined, message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const NO_FLOW_VALUE = '__none__';

const expiryPresets = computed(() => [
  { label: t('profileModal.expiresPreset7d'), days: 7 },
  { label: t('profileModal.expiresPreset30d'), days: 30 },
  { label: t('profileModal.expiresPreset90d'), days: 90 },
  { label: t('profileModal.expiresPreset1y'), years: 1 },
]);

const activeTab = ref<'basic' | 'inbounds'>('basic');
const savingUser = ref(false);

const form = reactive({
  email: '',
  note: '',
  enable: true,
  subSync: true,
  uuid: '',
  password: '',
  flow: 'xtls-rprx-vision',
  totalGBInput: 0,
  resetDay: 0,
  maxOnlineIps: 0,
  maxIpAction: 'alert' as 'alert' | 'disable',
  expiryLocal: '',
  inboundScope: 'manual' as UserInboundScope,
  allowedWorkerIds: [] as string[],
  allowedProtocols: [] as string[],
  inboundIds: [] as string[],
});

const scopeOptions = computed<Array<{ id: UserInboundScope; label: string }>>(() => [
  { id: 'manual', label: t('agents.modals.userEditor.scopeManual') },
  { id: 'all', label: t('agents.modals.userEditor.scopeAll') },
  { id: 'workers', label: t('agents.modals.userEditor.scopeWorkers') },
  { id: 'protocols', label: t('agents.modals.userEditor.scopeProtocols') },
]);

const protocolScopeOptions = computed(() => {
  const byProto = new Map<string, { value: string; label: string; cores: string[] }>();
  for (const core of coreCatalog.value.cores) {
    for (const proto of core.protocols) {
      const id = proto.id?.trim();
      if (!id) continue;
      const existing = byProto.get(id);
      if (existing) {
        if (!existing.cores.includes(core.name)) {
          existing.cores.push(core.name);
        }
      } else {
        byProto.set(id, {
          value: id,
          label: proto.label,
          cores: [core.name],
        });
      }
    }
  }
  if (byProto.size === 0) {
    return INBOUND_PROTOCOL_OPTIONS;
  }
  return Array.from(byProto.values()).map((item) => ({
    value: item.value,
    label: `${item.label} (${item.cores.join(' / ')})`,
  }));
});

const assignableInbounds = computed(() => props.inbounds.filter((ib) => !ib.tag?.startsWith('relay-in-')));

const effectiveAuthorizedCount = computed(() => {
  if (form.inboundScope === 'all') return assignableInbounds.value.length;
  if (form.inboundScope === 'workers') {
    const set = new Set(form.allowedWorkerIds);
    return assignableInbounds.value.filter((ib) => set.has(ib.workerId)).length;
  }
  if (form.inboundScope === 'protocols') {
    const set = new Set(form.allowedProtocols.map((p) => p.toLowerCase()));
    return assignableInbounds.value.filter((ib) => set.has(ib.protocol.toLowerCase())).length;
  }
  return form.inboundIds.length;
});

const groupedInbounds = computed(() => {
  const byWorker = new Map<string, InboundSpec[]>();
  for (const ib of assignableInbounds.value) {
    const arr = byWorker.get(ib.workerId) || [];
    arr.push(ib);
    byWorker.set(ib.workerId, arr);
  }
  const groups: Array<{ workerId: string; workerName: string; host: string; inbounds: InboundSpec[] }> = [];
  for (const wk of props.workers) {
    const list = byWorker.get(wk.id);
    if (list && list.length > 0) {
      groups.push({
        workerId: wk.id,
        workerName: wk.name,
        host: getPublicHostText(wk.publicHost),
        inbounds: [...list].sort((a, b) => a.port - b.port),
      });
      byWorker.delete(wk.id);
    }
  }
  for (const [workerId, list] of byWorker.entries()) {
    groups.push({
      workerId,
      workerName: workerId,
      host: '-',
      inbounds: [...list].sort((a, b) => a.port - b.port),
    });
  }
  return groups;
});

function initForm() {
  activeTab.value = props.initialTab || 'basic';
  const u = props.editingUser;
  if (u) {
    form.email = u.email || '';
    form.note = u.note || '';
    form.enable = u.enable !== false;
    form.subSync = u.subSync !== false;
    form.uuid = u.uuid || '';
    form.password = u.password || '';
    form.flow = u.flow || 'xtls-rprx-vision';
    form.totalGBInput = u.totalGB ? Number((u.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
    form.resetDay = u.resetDay || 0;
    form.maxOnlineIps = u.maxOnlineIps || 0;
    form.maxIpAction = u.maxIpAction === 'disable' ? 'disable' : 'alert';
    form.expiryLocal = toDatetimeLocal(u.expiryTime || 0);
    form.inboundScope = u.inboundScope || 'manual';
    form.allowedWorkerIds = [...(u.allowedWorkerIds || [])];
    form.allowedProtocols = [...(u.allowedProtocols || [])];
    form.inboundIds = [...(u.inboundIds || [])];
    return;
  }

  form.email = '';
  form.note = '';
  form.enable = true;
  form.subSync = true;
  form.uuid = '';
  form.password = '';
  form.flow = 'xtls-rprx-vision';
  form.totalGBInput = 0;
  form.resetDay = 0;
  form.maxOnlineIps = 0;
  form.maxIpAction = 'alert';
  form.expiryLocal = '';
  form.inboundScope = 'manual';
  form.allowedWorkerIds = [];
  form.allowedProtocols = [];
  form.inboundIds = [...(props.defaultInboundIds || [])];
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
  { immediate: true },
);

async function generateCredential(field: 'uuid' | 'password') {
  try {
    const res = await fetchAgentXrayUuid<{ success: boolean; uuid: string }>();
    if (res.success && res.uuid) {
      form[field] = res.uuid;
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}

function toggleInboundSelection(inboundId: string) {
  if (form.inboundIds.includes(inboundId)) {
    form.inboundIds = form.inboundIds.filter((id) => id !== inboundId);
  } else {
    form.inboundIds = [...form.inboundIds, inboundId];
  }
}

function isWorkerAllSelected(inbounds: InboundSpec[]): boolean {
  return inbounds.length > 0 && inbounds.every((ib) => form.inboundIds.includes(ib.id));
}

function toggleWorkerInbounds(inbounds: InboundSpec[]) {
  const ids = inbounds.map((ib) => ib.id);
  if (isWorkerAllSelected(inbounds)) {
    const removeSet = new Set(ids);
    form.inboundIds = form.inboundIds.filter((id) => !removeSet.has(id));
  } else {
    const next = new Set(form.inboundIds);
    for (const id of ids) next.add(id);
    form.inboundIds = Array.from(next);
  }
}

function selectAllInbounds() {
  form.inboundIds = assignableInbounds.value.map((ib) => ib.id);
}

function toggleAllowedWorker(workerId: string) {
  if (form.allowedWorkerIds.includes(workerId)) {
    form.allowedWorkerIds = form.allowedWorkerIds.filter((id) => id !== workerId);
  } else {
    form.allowedWorkerIds = [...form.allowedWorkerIds, workerId];
  }
}

function toggleAllowedProtocol(proto: string) {
  if (form.allowedProtocols.includes(proto)) {
    form.allowedProtocols = form.allowedProtocols.filter((p) => p !== proto);
  } else {
    form.allowedProtocols = [...form.allowedProtocols, proto];
  }
}

function clearAllInbounds() {
  form.inboundIds = [];
}

async function submitUser() {
  if (!form.email.trim()) {
    emit('flash', t('agents.modals.userEditor.emailRequired'), true);
    activeTab.value = 'basic';
    return;
  }
  savingUser.value = true;
  try {
    const payload = {
      email: form.email.trim(),
      note: form.note.trim(),
      enable: form.enable,
      subSync: form.subSync,
      uuid: form.uuid.trim() || undefined,
      password: form.password.trim() || undefined,
      flow: form.flow.trim(),
      totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
      resetDay: Math.max(0, Math.min(28, Math.trunc(Number(form.resetDay) || 0))),
      maxOnlineIps: Math.max(0, Math.trunc(Number(form.maxOnlineIps) || 0)),
      maxIpAction: form.maxIpAction,
      expiryTime: fromDatetimeLocal(form.expiryLocal),
      inboundScope: form.inboundScope,
      allowedWorkerIds: form.inboundScope === 'workers' ? form.allowedWorkerIds : [],
      allowedProtocols: form.inboundScope === 'protocols' ? form.allowedProtocols : [],
      inboundIds: form.inboundScope === 'manual' ? form.inboundIds : [],
    };

    const editId = props.editingUser?.id;
    const res = await saveAgentUser<{
      success: boolean;
      user?: UserSpec;
      syncedCount?: number;
      error?: string;
    }>(editId, payload);

    if (res.success) {
      const prefix = editId
        ? t('agents.modals.userEditor.savedUpdatedPrefix')
        : t('agents.modals.userEditor.savedCreatedPrefix');
      const msg = t('agents.modals.userEditor.savedMessage', {
        prefix,
        count: res.syncedCount ?? 0,
      });
      emit('update:show', false);
      emit('saved', res.user?.id, msg);
    } else {
      emit('flash', res.error || t('agents.modals.userEditor.saveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingUser.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <DialogTitle>
          {{
            editingUser
              ? t('agents.modals.userEditor.editTitle', { email: editingUser.email })
              : t('agents.modals.userEditor.createTitle')
          }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          {{ t('agents.modals.userEditor.subtitle') }}
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Site-wide segmented modal tabs -->
          <Tabs
            :model-value="activeTab"
            @update:model-value="
              (val) => {
                activeTab = val as 'basic' | 'inbounds';
              }
            "
          >
            <TabsList variant="modal">
              <TabsTrigger value="basic" variant="modal">{{ t('agents.modals.userEditor.tabBasic') }}</TabsTrigger>
              <TabsTrigger value="inbounds" variant="modal">
                {{ t('agents.modals.userEditor.tabInbounds', { count: effectiveAuthorizedCount }) }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <!-- TAB: basic -->
          <div v-if="activeTab === 'basic'" class="space-y-3">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.statusAndSync') }}</span>
              <div class="flex flex-wrap items-center gap-5">
                <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="form.enable" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                    t('agents.modals.userEditor.enableUser')
                  }}</span>
                </label>
                <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="form.subSync" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                    t('agents.modals.userEditor.syncToSub')
                  }}</span>
                </label>
              </div>
            </div>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.emailLabel') }}</span>
              <input
                v-model="form.email"
                :placeholder="t('agents.modals.userEditor.emailPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.noteLabel') }}</span>
              <input
                v-model="form.note"
                :placeholder="t('agents.modals.userEditor.notePlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <div class="border-t border-line pt-3 space-y-3">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.totalGbLabel') }}</span>
                <div class="flex flex-wrap items-center gap-2">
                  <input
                    v-model.number="form.totalGBInput"
                    class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    min="0"
                    step="1"
                    type="number"
                  />
                  <span class="text-[11px] text-fg-muted">{{ t('agents.modals.userEditor.totalGbHint') }}</span>
                </div>
              </label>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.resetDayLabel') }}</span>
                <div class="flex flex-wrap items-center gap-2">
                  <input
                    v-model.number="form.resetDay"
                    class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    max="28"
                    min="0"
                    placeholder="0"
                    step="1"
                    type="number"
                  />
                  <span class="text-[11px] text-fg-muted">{{ t('agents.modals.userEditor.resetDayHint') }}</span>
                </div>
              </label>

              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.maxOnlineIpsLabel') }}</span>
                <div class="flex flex-wrap items-center gap-2">
                  <input
                    v-model.number="form.maxOnlineIps"
                    class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    min="0"
                    placeholder="0"
                    step="1"
                    type="number"
                  />
                  <span class="text-[11px] text-fg-muted">{{ t('agents.modals.userEditor.maxOnlineIpsHint') }}</span>
                </div>
              </label>

              <div
                v-if="(form.maxOnlineIps || 0) > 0"
                class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
              >
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.maxIpActionLabel') }}</span>
                <Select
                  :model-value="form.maxIpAction"
                  @update:model-value="
                    (val) => {
                      form.maxIpAction = val === 'disable' ? 'disable' : 'alert';
                    }
                  "
                >
                  <SelectTrigger class="w-full sm:w-56" data-testid="user-max-ip-action-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="alert">{{ t('agents.modals.userEditor.maxIpActionAlert') }}</SelectItem>
                    <SelectItem value="disable">{{ t('agents.modals.userEditor.maxIpActionDisable') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.expiryLabel') }}</span>
                <DatePicker
                  v-model="form.expiryLocal"
                  :aria-label="t('agents.modals.userEditor.expiryLabel')"
                  :presets="expiryPresets"
                  show-time
                  size="sm"
                />
              </div>
            </div>

            <div class="border-t border-line pt-3 space-y-3">
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.uuidLabel') }}</span>
                <div class="flex gap-1.5">
                  <input
                    v-model="form.uuid"
                    :placeholder="t('agents.modals.userEditor.uuidPlaceholder')"
                    class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                  <button
                    class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                    type="button"
                    @click="generateCredential('uuid')"
                  >
                    {{ t('agents.modals.userEditor.randomBtn') }}
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.userEditor.passwordLabel') }}</span>
                <div class="flex gap-1.5">
                  <input
                    v-model="form.password"
                    :placeholder="t('agents.modals.userEditor.passwordPlaceholder')"
                    class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                  <button
                    class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                    type="button"
                    @click="generateCredential('password')"
                  >
                    {{ t('agents.modals.userEditor.randomBtn') }}
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">VLESS Flow</span>
                <Select
                  :model-value="form.flow || NO_FLOW_VALUE"
                  @update:model-value="
                    (val) => {
                      form.flow = val === NO_FLOW_VALUE ? '' : String(val ?? '');
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="opt in FLOW_OPTIONS"
                      :key="opt.value || NO_FLOW_VALUE"
                      :value="opt.value || NO_FLOW_VALUE"
                    >
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>

          <!-- TAB: inbounds -->
          <div v-else class="space-y-3">
            <div class="space-y-1.5">
              <span class="block text-fg-muted">{{ t('agents.modals.userEditor.scopeLabel') }}</span>
              <Tabs
                :model-value="form.inboundScope"
                @update:model-value="
                  (val) => {
                    form.inboundScope = val as UserInboundScope;
                  }
                "
              >
                <TabsList variant="modal">
                  <TabsTrigger v-for="opt in scopeOptions" :key="opt.id" :value="opt.id" class="px-2.5" variant="modal">
                    {{ opt.label }}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>

            <div v-if="form.inboundScope === 'all'" class="modal-section-card rounded-md p-4 space-y-1.5">
              <div class="font-semibold text-fg">
                {{ t('agents.modals.userEditor.allAuthorizedTitle', { count: assignableInbounds.length }) }}
              </div>
              <p class="text-[11px] text-fg-muted leading-relaxed">
                {{ t('agents.modals.userEditor.allAuthorizedDesc') }}
              </p>
            </div>

            <div v-else-if="form.inboundScope === 'workers'" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-fg-muted">
                  {{
                    t('agents.modals.userEditor.selectedWorkersCount', {
                      selected: form.allowedWorkerIds.length,
                      hits: effectiveAuthorizedCount,
                    })
                  }}
                </span>
                <div class="flex items-center gap-1.5">
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="form.allowedWorkerIds = workers.map((w) => w.id)"
                  >
                    {{ t('agents.modals.userEditor.selectAllWorkers') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="form.allowedWorkerIds = []"
                  >
                    {{ t('agents.modals.userEditor.clear') }}
                  </button>
                </div>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-[45vh] overflow-y-auto">
                <label
                  v-for="wk in workers"
                  :key="wk.id"
                  :class="
                    form.allowedWorkerIds.includes(wk.id)
                      ? 'border-line-strong bg-active/60'
                      : 'border-line bg-inset/40 hover:border-line-strong'
                  "
                  class="flex items-center justify-between gap-2 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <Checkbox
                      :model-value="form.allowedWorkerIds.includes(wk.id)"
                      @update:model-value="toggleAllowedWorker(wk.id)"
                    />
                    <span class="font-medium text-fg truncate">{{ wk.name }}</span>
                  </div>
                  <span class="font-mono text-[11px] text-fg-muted shrink-0">
                    {{
                      t('agents.modals.userEditor.inboundCountSuffix', {
                        count: assignableInbounds.filter((ib) => ib.workerId === wk.id).length,
                      })
                    }}
                  </span>
                </label>
              </div>
            </div>

            <div v-else-if="form.inboundScope === 'protocols'" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-fg-muted">
                  {{
                    t('agents.modals.userEditor.selectedProtocolsCount', {
                      selected: form.allowedProtocols.length,
                      hits: effectiveAuthorizedCount,
                    })
                  }}
                </span>
                <div class="flex items-center gap-1.5">
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="form.allowedProtocols = protocolScopeOptions.map((p) => p.value)"
                  >
                    {{ t('agents.modals.userEditor.selectAllProtocols') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="form.allowedProtocols = []"
                  >
                    {{ t('agents.modals.userEditor.clear') }}
                  </button>
                </div>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-[45vh] overflow-y-auto">
                <label
                  v-for="opt in protocolScopeOptions"
                  :key="opt.value"
                  :class="
                    form.allowedProtocols.includes(opt.value)
                      ? 'border-line-strong bg-active/60'
                      : 'border-line bg-inset/40 hover:border-line-strong'
                  "
                  class="flex items-center justify-between gap-2 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <Checkbox
                      :model-value="form.allowedProtocols.includes(opt.value)"
                      @update:model-value="toggleAllowedProtocol(opt.value)"
                    />
                    <span class="font-medium text-fg truncate">{{ opt.label }}</span>
                  </div>
                  <span class="font-mono text-[11px] text-fg-muted shrink-0">
                    {{
                      t('agents.modals.userEditor.inboundCountSuffix', {
                        count: assignableInbounds.filter((ib) => ib.protocol === opt.value).length,
                      })
                    }}
                  </span>
                </label>
              </div>
            </div>

            <template v-else>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-fg-muted">
                  {{
                    t('agents.modals.userEditor.manualAuthorizedCount', {
                      selected: form.inboundIds.length,
                      total: assignableInbounds.length,
                    })
                  }}
                </span>
                <div class="flex items-center gap-1.5">
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="selectAllInbounds"
                  >
                    {{ t('agents.modals.userEditor.selectAll') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    type="button"
                    @click="clearAllInbounds"
                  >
                    {{ t('agents.modals.userEditor.clear') }}
                  </button>
                </div>
              </div>

              <div
                v-if="groupedInbounds.length === 0"
                class="modal-section-card rounded-md p-6 text-center text-fg-muted"
              >
                {{ t('agents.modals.userEditor.emptyInboundsHint') }}
              </div>

              <div v-else class="space-y-2.5 max-h-[52vh] overflow-y-auto pr-0.5">
                <div
                  v-for="group in groupedInbounds"
                  :key="group.workerId"
                  class="modal-section-card rounded-md overflow-hidden"
                >
                  <div class="px-3.5 py-2 border-b border-line/70 bg-inset/40 flex items-center justify-between gap-2">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="font-semibold text-fg truncate">{{ group.workerName }}</span>
                      <span
                        :class="hideIp && group.host !== '-' ? BLURRED_IP_CLASS : ''"
                        class="font-mono text-[11px] text-fg-muted"
                        >{{ group.host }}</span
                      >
                    </div>
                    <button
                      class="text-[11px] text-fg-muted hover:text-fg hover:underline shrink-0"
                      type="button"
                      @click="toggleWorkerInbounds(group.inbounds)"
                    >
                      {{
                        isWorkerAllSelected(group.inbounds)
                          ? t('agents.modals.userEditor.deselectWorker')
                          : t('agents.modals.userEditor.selectWorker')
                      }}
                    </button>
                  </div>
                  <div class="divide-y divide-line/40">
                    <label
                      v-for="ib in group.inbounds"
                      :key="ib.id"
                      class="px-3.5 py-2 flex items-center justify-between gap-3 cursor-pointer hover:bg-hover/40 transition-colors"
                    >
                      <div class="flex items-center gap-2.5 min-w-0">
                        <Checkbox
                          :model-value="form.inboundIds.includes(ib.id)"
                          @update:model-value="toggleInboundSelection(ib.id)"
                        />
                        <span class="font-medium text-fg truncate">{{ ib.remark }}</span>
                      </div>
                      <div class="flex items-center gap-2 shrink-0 font-mono text-[11px]">
                        <span class="px-1.5 py-0.5 rounded border border-line bg-hover text-fg uppercase">
                          {{ ib.protocol }}
                        </span>
                        <span class="text-fg-muted">:{{ ib.port }}</span>
                        <span
                          :class="
                            ib.enabled
                              ? 'bg-status-success-bg text-status-success border-status-success-border'
                              : 'bg-hover text-fg-muted border-line'
                          "
                          class="px-1.5 py-0.5 rounded border text-[10px] font-sans"
                        >
                          {{
                            ib.enabled ? t('agents.modals.userEditor.enabled') : t('agents.modals.userEditor.disabled')
                          }}
                        </span>
                      </div>
                    </label>
                  </div>
                </div>
              </div>
            </template>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.userEditor.cancel') }}
        </Button>
        <Button :disabled="savingUser" type="button" variant="primary" @click="submitUser">
          <Loader2 v-if="savingUser" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            savingUser ? t('agents.modals.userEditor.savingAndDispatching') : t('agents.modals.userEditor.saveAndSync')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
