<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { Loader2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  BYTES_PER_GB,
  FLOW_OPTIONS,
  INBOUND_PROTOCOL_OPTIONS,
  formatPublicHost,
  fromDatetimeLocal,
  toDatetimeLocal,
} from '../constants.js';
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

const NO_FLOW_VALUE = '__none__';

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
  expiryLocal: '',
  inboundScope: 'manual' as UserInboundScope,
  allowedWorkerIds: [] as string[],
  allowedProtocols: [] as string[],
  inboundIds: [] as string[],
});

const SCOPE_OPTIONS: Array<{ id: UserInboundScope; label: string }> = [
  { id: 'manual', label: '手动勾选入站' },
  { id: 'all', label: '全网全部入站' },
  { id: 'workers', label: '按主机自动授权' },
  { id: 'protocols', label: '按协议自动授权' },
];

const assignableInbounds = computed(() =>
  props.inbounds.filter((ib) => !ib.tag?.startsWith('relay-in-')),
);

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
        host: formatPublicHost(wk.publicHost, Boolean(props.hideIp)),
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
);

async function generateCredential(field: 'uuid' | 'password') {
  try {
    const res = await request<{ success: boolean; uuid: string }>('/api/agent/xray/uuid');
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
    emit('flash', '请填写用户 Email / 标识名称', true);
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
      expiryTime: fromDatetimeLocal(form.expiryLocal),
      inboundScope: form.inboundScope,
      allowedWorkerIds: form.inboundScope === 'workers' ? form.allowedWorkerIds : [],
      allowedProtocols: form.inboundScope === 'protocols' ? form.allowedProtocols : [],
      inboundIds: form.inboundScope === 'manual' ? form.inboundIds : [],
    };

    const editId = props.editingUser?.id;
    const url = editId ? `/api/agent/users/${encodeURIComponent(editId)}` : '/api/agent/users';
    const method = editId ? 'PUT' : 'POST';

    const res = await request<{
      success: boolean;
      user?: UserSpec;
      syncedCount?: number;
      error?: string;
    }>(url, { method, body: JSON.stringify(payload) });

    if (res.success) {
      const msg = `${editId ? '用户已更新' : '用户已创建'}，并同步关联主机与 MiHub 节点（${res.syncedCount ?? 0} 条）`;
      emit('update:show', false);
      emit('saved', res.user?.id, msg);
    } else {
      emit('flash', res.error || '保存用户失败', true);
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
          {{ editingUser ? `编辑用户 · ${editingUser.email}` : '新建全局用户' }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          统一配置凭证、共享配额与到期时间，按需授权任意主机的入站节点
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Site-wide segmented modal tabs -->
        <Tabs :model-value="activeTab" @update:model-value="(val) => { activeTab = val as 'basic' | 'inbounds'; }">
          <TabsList variant="modal">
            <TabsTrigger value="basic" variant="modal">基础与配额</TabsTrigger>
            <TabsTrigger value="inbounds" variant="modal">
              授权入站 ({{ effectiveAuthorizedCount }})
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <!-- TAB: basic -->
        <div v-if="activeTab === 'basic'" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">状态与同步</span>
            <div class="flex flex-wrap items-center gap-5">
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="form.enable" />
                <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">启用用户</span>
              </label>
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="form.subSync" />
                <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">同步到 MiHub 节点库</span>
              </label>
            </div>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">用户标识 / Email</span>
            <input
              v-model="form.email"
              type="text"
              placeholder="如 alice 或 alice@example.com（全局唯一）"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">备注</span>
            <input
              v-model="form.note"
              type="text"
              placeholder="可选备注信息"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <div class="border-t border-line pt-3 space-y-3">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">共享流量上限</span>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model.number="form.totalGBInput"
                  type="number"
                  min="0"
                  step="1"
                  class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <span class="text-[11px] text-fg-muted">GB（0 不限，跨授权入站共享累计）</span>
              </div>
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">每月重置日</span>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model.number="form.resetDay"
                  type="number"
                  min="0"
                  max="28"
                  step="1"
                  placeholder="0"
                  class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <span class="text-[11px] text-fg-muted">日（0 关闭，1–28 自动清零）</span>
              </div>
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">并发 IP 上限</span>
              <div class="flex flex-wrap items-center gap-2">
                <input
                  v-model.number="form.maxOnlineIps"
                  type="number"
                  min="0"
                  step="1"
                  placeholder="0"
                  class="w-32 shrink-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <span class="text-[11px] text-fg-muted">个（0 不限，跨在线主机去重统计）</span>
              </div>
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">到期时间</span>
              <input
                v-model="form.expiryLocal"
                type="datetime-local"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              />
            </label>
          </div>

          <div class="border-t border-line pt-3 space-y-3">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">统一 UUID</span>
              <div class="flex gap-1.5">
                <input
                  v-model="form.uuid"
                  type="text"
                  placeholder="留空自动生成（用于 VLESS / VMess / TUIC）"
                  class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <button
                  type="button"
                  class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                  @click="generateCredential('uuid')"
                >
                  随机
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">统一密码</span>
              <div class="flex gap-1.5">
                <input
                  v-model="form.password"
                  type="text"
                  placeholder="留空自动生成（用于 Trojan / HY2 / AnyTLS / TUIC / SS）"
                  class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                />
                <button
                  type="button"
                  class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                  @click="generateCredential('password')"
                >
                  随机
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">VLESS Flow</span>
              <Select
                :model-value="form.flow || NO_FLOW_VALUE"
                @update:model-value="(val) => { form.flow = val === NO_FLOW_VALUE ? '' : String(val ?? ''); }"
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
            <span class="block text-fg-muted">授权方式（支持按主机或协议自动继承后续新建入站）</span>
            <Tabs
              :model-value="form.inboundScope"
              @update:model-value="(val) => { form.inboundScope = val as UserInboundScope; }"
            >
              <TabsList variant="modal">
                <TabsTrigger v-for="opt in SCOPE_OPTIONS" :key="opt.id" :value="opt.id" class="px-2.5" variant="modal">
                  {{ opt.label }}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div
            v-if="form.inboundScope === 'all'"
            class="modal-section-card rounded-md p-4 space-y-1.5"
          >
            <div class="font-semibold text-fg">
              已授权全网全部 {{ assignableInbounds.length }} 个入站
            </div>
            <p class="text-[11px] text-fg-muted leading-relaxed">
              该用户将自动拥有所有现有主机与未来新部署入站（不含内部中转落地入站）的访问权限，并自动同步对应节点至 MiHub。
            </p>
          </div>

          <div v-else-if="form.inboundScope === 'workers'" class="space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-fg-muted">
                已选 {{ form.allowedWorkerIds.length }} 台主机（当前命中 {{ effectiveAuthorizedCount }} 个入站）
              </span>
              <div class="flex items-center gap-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="form.allowedWorkerIds = workers.map((w) => w.id)"
                >
                  全选主机
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="form.allowedWorkerIds = []"
                >
                  清空
                </button>
              </div>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-[45vh] overflow-y-auto">
              <label
                v-for="wk in workers"
                :key="wk.id"
                class="flex items-center justify-between gap-2 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
                :class="
                  form.allowedWorkerIds.includes(wk.id)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
              >
                <div class="flex items-center gap-2 min-w-0">
                  <Checkbox
                    :model-value="form.allowedWorkerIds.includes(wk.id)"
                    @update:model-value="toggleAllowedWorker(wk.id)"
                  />
                  <span class="font-medium text-fg truncate">{{ wk.name }}</span>
                </div>
                <span class="font-mono text-[11px] text-fg-muted shrink-0">
                  {{ assignableInbounds.filter((ib) => ib.workerId === wk.id).length }} 入站
                </span>
              </label>
            </div>
          </div>

          <div v-else-if="form.inboundScope === 'protocols'" class="space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-fg-muted">
                已选 {{ form.allowedProtocols.length }} 种协议（当前命中 {{ effectiveAuthorizedCount }} 个入站）
              </span>
              <div class="flex items-center gap-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="form.allowedProtocols = INBOUND_PROTOCOL_OPTIONS.map((p) => p.value)"
                >
                  全选协议
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="form.allowedProtocols = []"
                >
                  清空
                </button>
              </div>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <label
                v-for="opt in INBOUND_PROTOCOL_OPTIONS"
                :key="opt.value"
                class="flex items-center justify-between gap-2 rounded-md border px-3 py-2.5 cursor-pointer transition-colors"
                :class="
                  form.allowedProtocols.includes(opt.value)
                    ? 'border-line-strong bg-active/60'
                    : 'border-line bg-inset/40 hover:border-line-strong'
                "
              >
                <div class="flex items-center gap-2 min-w-0">
                  <Checkbox
                    :model-value="form.allowedProtocols.includes(opt.value)"
                    @update:model-value="toggleAllowedProtocol(opt.value)"
                  />
                  <span class="font-medium text-fg truncate">{{ opt.label }}</span>
                </div>
                <span class="font-mono text-[11px] text-fg-muted shrink-0">
                  {{ assignableInbounds.filter((ib) => ib.protocol === opt.value).length }} 入站
                </span>
              </label>
            </div>
          </div>

          <template v-else>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-fg-muted">
              已授权 {{ form.inboundIds.length }} / {{ assignableInbounds.length }} 个可用入站
            </span>
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                @click="selectAllInbounds"
              >
                全选全部
              </button>
              <button
                type="button"
                class="inline-flex h-7 px-2.5 items-center justify-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                @click="clearAllInbounds"
              >
                清空
              </button>
            </div>
          </div>

          <div
            v-if="groupedInbounds.length === 0"
            class="modal-section-card rounded-md p-6 text-center text-fg-muted"
          >
            当前暂无可授权的入站，请先在「主机与入站」中创建入站配置。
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
                  <span class="font-mono text-[11px] text-fg-muted">{{ group.host }}</span>
                </div>
                <button
                  type="button"
                  class="text-[11px] text-fg-muted hover:text-fg hover:underline shrink-0"
                  @click="toggleWorkerInbounds(group.inbounds)"
                >
                  {{ isWorkerAllSelected(group.inbounds) ? '取消全选该主机' : '全选该主机' }}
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
                      class="px-1.5 py-0.5 rounded border text-[10px] font-sans"
                      :class="
                        ib.enabled
                          ? 'bg-status-success-bg text-status-success border-status-success-border'
                          : 'bg-hover text-fg-muted border-line'
                      "
                    >
                      {{ ib.enabled ? '启用' : '停用' }}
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
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="savingUser" type="button" variant="primary" @click="submitUser">
          <Loader2 v-if="savingUser" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ savingUser ? '保存并下发中...' : '保存并同步节点' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
