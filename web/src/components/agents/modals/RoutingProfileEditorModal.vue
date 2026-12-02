<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { ArrowDown, ArrowUp, Loader2, Plus, Trash2 } from '@lucide/vue';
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
  ROUTING_QUICK_DOMAINS,
  ROUTING_QUICK_IPS,
  formatPublicHost,
  splitCommaList,
} from '../constants.js';
import type { BalancerSpec, GlobalOutboundSpec, RoutingProfileSpec, RoutingRuleSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingProfile: RoutingProfileSpec | null;
  cloningProfile?: RoutingProfileSpec | null;
  workers: WorkerInfo[];
  globalOutbounds: GlobalOutboundSpec[];
  balancers?: BalancerSpec[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const activeTab = ref<'basic' | 'rules'>('basic');
const saving = ref(false);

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

const outboundTagOptions = computed(() => {
  const opts = [
    { value: 'direct', label: '→ direct (直连)' },
    { value: 'blocked', label: '→ blocked (黑洞拦截)' },
  ];
  for (const b of props.balancers || []) {
    opts.push({
      value: `balancer:${b.tag}`,
      label: `⚖ balancer:${b.tag} (${b.strategy}${b.remark ? ` · ${b.remark}` : ''})`,
    });
  }
  for (const gob of props.globalOutbounds) {
    opts.push({
      value: gob.tag,
      label: `→ ${gob.tag} (${gob.protocol}${gob.remark ? ` · ${gob.remark}` : ''})`,
    });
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

function initForm() {
  activeTab.value = 'basic';
  draftRule.remark = '';
  draftRule.inboundTag = '';
  draftRule.domain = '';
  draftRule.ip = '';
  draftRule.port = '';
  draftRule.network = '';
  draftRule.protocol = '';
  draftRule.target = 'blocked';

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
);

function toggleWorker(id: string) {
  if (form.workerIds.includes(id)) {
    form.workerIds = form.workerIds.filter((x) => x !== id);
  } else {
    form.workerIds = [...form.workerIds, id];
  }
}

function hasQuickTag(field: 'domain' | 'ip', tag: string): boolean {
  return splitCommaList(draftRule[field]).includes(tag);
}

function toggleQuickTag(field: 'domain' | 'ip', tag: string) {
  const list = splitCommaList(draftRule[field]);
  const idx = list.indexOf(tag);
  if (idx >= 0) {
    list.splice(idx, 1);
  } else {
    list.push(tag);
  }
  draftRule[field] = list.join(', ');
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
    emit('flash', '请至少填写一项匹配条件（Domain / IP / Port / Network / InboundTag / Protocol）', true);
    return;
  }
  const rawTarget = draftRule.target || 'direct';
  const isBalancer = rawTarget.startsWith('balancer:');
  form.rules.push({
    id: `rt-${Date.now().toString(36)}-${form.rules.length + 1}`,
    remark: draftRule.remark.trim() || `规则 #${form.rules.length + 1}`,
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
  draftRule.remark = '';
  draftRule.inboundTag = '';
  draftRule.domain = '';
  draftRule.ip = '';
  draftRule.port = '';
  draftRule.network = '';
  draftRule.protocol = '';
}

function moveRule(idx: number, delta: -1 | 1) {
  const target = idx + delta;
  if (target < 0 || target >= form.rules.length) return;
  const copy = [...form.rules];
  const [item] = copy.splice(idx, 1);
  copy.splice(target, 0, item);
  form.rules = copy;
}

function removeRule(idx: number) {
  form.rules.splice(idx, 1);
}

async function submitProfile() {
  if (!form.name.trim()) {
    emit('flash', '请填写策略集名称', true);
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
    const url = editId
      ? `/api/agent/routing-profiles/${encodeURIComponent(editId)}`
      : '/api/agent/routing-profiles';
    const method = editId ? 'PUT' : 'POST';

    const res = await request<{ success: boolean; error?: string }>(url, {
      method,
      body: JSON.stringify(payload),
    });
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? '已更新路由策略集并同步下发至关联主机' : '已创建路由策略集并同步下发至关联主机');
    } else {
      emit('flash', res.error || '保存路由策略集失败', true);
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
        <DialogTitle>
          {{
            editingProfile
              ? `编辑路由策略集 · ${editingProfile.name}`
              : cloningProfile
                ? `克隆策略集（基于 ${cloningProfile.name}）`
                : '新建路由策略集'
          }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          定义可复用的分流/拦截规则组合，按优先级自动编译下发到目标主机
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Site-wide segmented modal tabs -->
        <Tabs :model-value="activeTab" @update:model-value="(val) => { activeTab = val as 'basic' | 'rules'; }">
          <TabsList variant="modal">
            <TabsTrigger value="basic" variant="modal">基础与生效主机</TabsTrigger>
            <TabsTrigger value="rules" variant="modal">规则明细 ({{ form.rules.length }})</TabsTrigger>
          </TabsList>
        </Tabs>

        <!-- TAB: basic -->
        <div v-if="activeTab === 'basic'" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">启用状态</span>
            <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
              <Switch v-model="form.enabled" />
              <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">启用此策略集</span>
            </label>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">策略集名称</span>
            <input
              v-model="form.name"
              type="text"
              placeholder="如 防滥用策略集 / AI 解锁分流"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">描述</span>
            <input
              v-model="form.description"
              type="text"
              placeholder="可选说明"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">编译优先级</span>
            <div class="flex items-center gap-2">
              <input
                v-model.number="form.priority"
                type="number"
                step="1"
                class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
              />
              <span class="text-[11px] text-fg-muted">数字越小越靠前匹配（默认 100）</span>
            </div>
          </label>

          <div class="border-t border-line pt-3 space-y-3">
            <div class="rounded-md border border-line bg-inset/40 p-3 flex items-center justify-between gap-3">
              <div>
                <div class="font-medium text-fg">应用到全网全部主机</div>
                <div class="text-[11px] text-fg-muted mt-0.5">所有现有主机及新接入主机自动挂载此策略集</div>
              </div>
              <Switch v-model="form.applyAllWorkers" aria-label="应用到全网主机" />
            </div>

            <div v-if="!form.applyAllWorkers" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-fg-muted">选择要挂载此策略集的主机 ({{ form.workerIds.length }}/{{ workers.length }})</span>
                <div class="flex items-center gap-2">
                  <button type="button" class="text-[11px] text-fg-muted hover:text-fg hover:underline" @click="form.workerIds = workers.map((w) => w.id)">全选</button>
                  <button type="button" class="text-[11px] text-fg-muted hover:text-fg hover:underline" @click="form.workerIds = []">清空</button>
                </div>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-48 overflow-y-auto">
                <label
                  v-for="wk in workers"
                  :key="wk.id"
                  class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
                  :class="
                    form.workerIds.includes(wk.id)
                      ? 'border-line-strong bg-active/60'
                      : 'border-line bg-inset/40 hover:border-line-strong'
                  "
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <Checkbox
                      :model-value="form.workerIds.includes(wk.id)"
                      @update:model-value="toggleWorker(wk.id)"
                    />
                    <span class="font-medium text-fg truncate">{{ wk.name }}</span>
                  </div>
                  <span class="font-mono text-[11px] text-fg-muted shrink-0">
                    {{ formatPublicHost(wk.publicHost, Boolean(hideIp)) }}
                  </span>
                </label>
              </div>
            </div>
          </div>
        </div>

        <!-- TAB: rules -->
        <div v-else class="space-y-3">
          <!-- Add Rule Box -->
          <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
            <div class="font-semibold text-fg">添加规则到策略集</div>
            <div class="grid grid-cols-1 sm:grid-cols-6 gap-2">
              <input v-model="draftRule.remark" type="text" placeholder="规则备注" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
              <input v-model="draftRule.domain" type="text" placeholder="domain (逗号分隔)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              <input v-model="draftRule.ip" type="text" placeholder="ip (逗号分隔)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              <input v-model="draftRule.protocol" type="text" placeholder="proto (如 bittorrent)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              <Select v-model="draftRule.target">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in outboundTagOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <button
                type="button"
                class="inline-flex h-8 px-3 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
                @click="addDraftRule"
              >
                <Plus class="h-3.5 w-3.5" />
                加入规则
              </button>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <input v-model="draftRule.port" type="text" placeholder="端口范围 (可选，如 443,8000-9000)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              <input v-model="draftRule.network" type="text" placeholder="网络协议 (可选，tcp / udp / tcp,udp)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              <input v-model="draftRule.inboundTag" type="text" placeholder="入站 Tag (可选，逗号分隔)" class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
            </div>
            <div class="space-y-1.5 pt-1">
              <div class="flex flex-wrap items-center gap-1">
                <span class="text-[11px] text-fg-muted shrink-0">Domain 快捷:</span>
                <button
                  v-for="tag in ROUTING_QUICK_DOMAINS"
                  :key="tag"
                  type="button"
                  class="inline-flex h-6 px-2 items-center rounded-md border font-mono text-[11px] transition-colors"
                  :class="
                    hasQuickTag('domain', tag)
                      ? 'border-line-strong bg-active text-fg font-semibold'
                      : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
                  "
                  @click="toggleQuickTag('domain', tag)"
                >
                  {{ tag }}
                </button>
              </div>
              <div class="flex flex-wrap items-center gap-1">
                <span class="text-[11px] text-fg-muted shrink-0">IP 快捷:</span>
                <button
                  v-for="tag in ROUTING_QUICK_IPS"
                  :key="tag"
                  type="button"
                  class="inline-flex h-6 px-2 items-center rounded-md border font-mono text-[11px] transition-colors"
                  :class="
                    hasQuickTag('ip', tag)
                      ? 'border-line-strong bg-active text-fg font-semibold'
                      : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
                  "
                  @click="toggleQuickTag('ip', tag)"
                >
                  {{ tag }}
                </button>
              </div>
            </div>
          </div>

          <!-- Existing Rules Table -->
          <div v-if="form.rules.length === 0" class="modal-section-card rounded-md p-6 text-center text-fg-muted">
            暂无规则，请通过上方表单添加。
          </div>
          <div v-else class="modal-section-card rounded-md overflow-hidden">
            <div class="max-h-64 overflow-auto">
            <table class="w-full text-left text-xs border-collapse">
              <thead>
                <tr class="border-b border-line bg-inset/50 text-[11px] text-fg-muted">
                  <th class="py-2 px-3 font-medium">启用</th>
                  <th class="py-2 px-3 font-medium">备注</th>
                  <th class="py-2 px-3 font-medium">匹配条件</th>
                  <th class="py-2 px-3 font-medium">目标出站</th>
                  <th class="py-2 px-3 font-medium text-right">排序 / 删除</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(r, idx) in form.rules"
                  :key="r.id || idx"
                  class="border-b border-line/40 last:border-0"
                >
                  <td class="py-2 px-3">
                    <Switch v-model="r.enabled" :aria-label="`启用规则 ${r.remark}`" />
                  </td>
                  <td class="py-2 px-3 font-medium text-fg">{{ r.remark || r.id }}</td>
                  <td class="py-2 px-3 font-mono text-[11px] text-fg-muted space-x-1">
                    <span v-if="r.inboundTag?.length">in:[{{ r.inboundTag.join(',') }}]</span>
                    <span v-if="r.domain?.length">domain:[{{ r.domain.join(',') }}]</span>
                    <span v-if="r.ip?.length">ip:[{{ r.ip.join(',') }}]</span>
                    <span v-if="r.port">port:[{{ r.port }}]</span>
                    <span v-if="r.network">net:[{{ r.network }}]</span>
                    <span v-if="r.protocol?.length">proto:[{{ r.protocol.join(',') }}]</span>
                  </td>
                  <td class="py-2 px-3 font-mono font-medium text-fg">
                    {{ r.balancerTag ? `balancer:${r.balancerTag}` : r.outboundTag }}
                  </td>
                  <td class="py-2 px-3 text-right whitespace-nowrap space-x-1">
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded border border-line text-fg-muted hover:text-fg disabled:opacity-40"
                      :disabled="idx === 0"
                      title="上移"
                      @click="moveRule(idx, -1)"
                    >
                      <ArrowUp class="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded border border-line text-fg-muted hover:text-fg disabled:opacity-40"
                      :disabled="idx === form.rules.length - 1"
                      title="下移"
                      @click="moveRule(idx, 1)"
                    >
                      <ArrowDown class="h-3 w-3" />
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded border border-line text-status-danger hover:bg-status-danger-bg"
                      title="移除规则"
                      @click="removeRule(idx)"
                    >
                      <Trash2 class="h-3 w-3" />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
            </div>
          </div>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="saving" type="button" variant="primary" @click="submitProfile">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? '保存中...' : '保存并同步主机' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
