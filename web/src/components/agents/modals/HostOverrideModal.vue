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
import { FINGERPRINT_OPTIONS, HOST_SECURITY_OPTIONS, splitCommaList } from '../constants.js';
import type { HostOverrideSpec, InboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingHost: HostOverrideSpec | null;
  inbounds: InboundSpec[];
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const saving = ref(false);

const form = reactive({
  enabled: true,
  remark: '',
  inboundIds: [] as string[],
  address: '',
  port: 0,
  security: 'same' as 'same' | 'tls' | 'reality' | 'none',
  sni: '',
  host: '',
  path: '',
  alpn: '',
  fingerprint: '',
  allowInsecureMode: 'inherit' as 'inherit' | 'true' | 'false',
  tags: '',
  sortOrder: 0,
});

const INHERIT_FP_VALUE = '__inherit__';

const fingerprintSelectOptions = computed(() => [
  { value: '', label: '沿用入站配置' },
  ...FINGERPRINT_OPTIONS,
]);

const allowInsecureOptions = [
  { value: 'inherit', label: '沿用入站配置' },
  { value: 'false', label: '校验证书 (false)' },
  { value: 'true', label: '跳过证书校验 (true)' },
];

const assignableInbounds = computed(() =>
  props.inbounds.filter((ib) => !String(ib.tag || '').startsWith('relay-in-')),
);

function workerName(workerId: string): string {
  return props.workers.find((w) => w.id === workerId)?.name || workerId;
}

function initForm() {
  const h = props.editingHost;
  if (h) {
    form.enabled = h.enabled !== false;
    form.remark = h.remark || '';
    form.inboundIds = [...(h.inboundIds || [])];
    form.address = h.address || '';
    form.port = Number(h.port || 0);
    form.security = (h.security || 'same') as typeof form.security;
    form.sni = h.sni || '';
    form.host = h.host || '';
    form.path = h.path || '';
    form.alpn = (h.alpn || []).join(',');
    form.fingerprint = h.fingerprint || '';
    form.allowInsecureMode = h.allowInsecure === true ? 'true' : h.allowInsecure === false ? 'false' : 'inherit';
    form.tags = (h.tags || []).join(', ');
    form.sortOrder = Number(h.sortOrder || 0);
    return;
  }

  form.enabled = true;
  form.remark = '';
  form.inboundIds = [];
  form.address = '';
  form.port = 0;
  form.security = 'same';
  form.sni = '';
  form.host = '';
  form.path = '';
  form.alpn = '';
  form.fingerprint = '';
  form.allowInsecureMode = 'inherit';
  form.tags = '';
  form.sortOrder = 0;
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
);

function toggleInbound(id: string) {
  if (form.inboundIds.includes(id)) {
    form.inboundIds = form.inboundIds.filter((x) => x !== id);
  } else {
    form.inboundIds = [...form.inboundIds, id];
  }
}

async function submitHost() {
  if (!form.address.trim()) {
    emit('flash', '请填写至少一个外部访问地址或优选 IP', true);
    return;
  }
  saving.value = true;
  try {
    const payload: Record<string, unknown> = {
      enabled: form.enabled,
      remark: form.remark.trim(),
      inboundIds: form.inboundIds,
      address: form.address.trim(),
      port: Number(form.port) || 0,
      security: form.security,
      sni: form.sni.trim(),
      host: form.host.trim(),
      path: form.path.trim(),
      alpn: splitCommaList(form.alpn),
      fingerprint: form.fingerprint.trim(),
      tags: splitCommaList(form.tags),
      sortOrder: Number(form.sortOrder) || 0,
    };
    if (form.allowInsecureMode === 'true') payload.allowInsecure = true;
    else if (form.allowInsecureMode === 'false') payload.allowInsecure = false;

    const editId = props.editingHost?.id;
    const url = editId ? `/api/agent/hosts/${encodeURIComponent(editId)}` : '/api/agent/hosts';
    const method = editId ? 'PUT' : 'POST';
    const res = await request<{ success: boolean; error?: string }>(url, {
      method,
      body: JSON.stringify(payload),
    });
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? '已更新端点覆写并同步节点池' : '已创建端点覆写并同步节点池');
    } else {
      emit('flash', res.error || '保存端点覆写失败', true);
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
          {{ editingHost ? `编辑端点覆写 · ${editingHost.remark}` : '新增外部端点覆写 (Host)' }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          为选定入站生成附加的外部连接入口（如 Cloudflare CDN 优选 IP 列表、国内中转入口域名）
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">启用状态</span>
          <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
            <Switch v-model="form.enabled" class="shrink-0" />
            <span class="text-xs sm:text-sm font-medium text-fg-muted">启用此端点覆写并自动同步到订阅池</span>
          </label>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">备注名称</span>
          <input
            v-model="form.remark"
            type="text"
            placeholder="如 CF 优选移动 / 广移中转入口"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right pt-1.5">外部地址列表</span>
          <div class="space-y-1">
            <textarea
              v-model="form.address"
              rows="3"
              placeholder="每行或逗号分隔多个地址，例如：&#10;104.16.123.1&#10;172.67.10.20&#10;cf-cdn.example.com"
              class="w-full px-3 py-2 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
            <span class="block text-[11px] text-fg-muted">
              填写多个 IP/域名时，每个地址会为已启用 <code class="px-1 rounded bg-hover">subSync</code> 的客户端各自生成一条节点（#1, #2 ...）。
            </span>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">覆写端口</span>
            <input
              v-model.number="form.port"
              type="number"
              min="0"
              max="65535"
              placeholder="0 表示沿用入站端口"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">安全模式</span>
            <Select
              :model-value="form.security"
              @update:model-value="(val) => { form.security = String(val) as typeof form.security; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in HOST_SECURITY_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </label>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">SNI 覆写</span>
            <input
              v-model="form.sni"
              type="text"
              placeholder="留空沿用入站 SNI"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">Host 请求头</span>
            <input
              v-model="form.host"
              type="text"
              placeholder="WS/XHTTP Host"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">Path / Service</span>
            <input
              v-model="form.path"
              type="text"
              placeholder="如 /ws 或 gRPC serviceName"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">uTLS 指纹</span>
            <Select
              :model-value="form.fingerprint || INHERIT_FP_VALUE"
              @update:model-value="(val) => { form.fingerprint = val === INHERIT_FP_VALUE ? '' : String(val ?? ''); }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in fingerprintSelectOptions"
                  :key="opt.value || INHERIT_FP_VALUE"
                  :value="opt.value || INHERIT_FP_VALUE"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">ALPN (逗号)</span>
            <input
              v-model="form.alpn"
              type="text"
              placeholder="如 h2,http/1.1"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">证书校验</span>
            <Select
              :model-value="form.allowInsecureMode"
              @update:model-value="(val) => { form.allowInsecureMode = String(val) as typeof form.allowInsecureMode; }"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in allowInsecureOptions" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">附加节点标签</span>
            <input
              v-model="form.tags"
              type="text"
              placeholder="如 CF优选, 移动 (逗号分隔)"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[100px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">排序权重</span>
            <input
              v-model.number="form.sortOrder"
              type="number"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg focus:border-line-strong focus:outline-none"
            />
          </label>
        </div>

        <div class="border-t border-line pt-3 space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-fg-muted font-medium">
              绑定生效入站 ({{ form.inboundIds.length }}/{{ assignableInbounds.length }})
            </span>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                @click="form.inboundIds = assignableInbounds.map((ib) => ib.id)"
              >
                全选
              </button>
              <button
                type="button"
                class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                @click="form.inboundIds = []"
              >
                清空
              </button>
            </div>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-44 overflow-y-auto">
            <label
              v-for="ib in assignableInbounds"
              :key="ib.id"
              class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
              :class="
                form.inboundIds.includes(ib.id)
                  ? 'border-line-strong bg-active/60'
                  : 'border-line bg-inset/40 hover:border-line-strong'
              "
            >
              <div class="flex items-center gap-2 min-w-0">
                <Checkbox
                  :model-value="form.inboundIds.includes(ib.id)"
                  @update:model-value="toggleInbound(ib.id)"
                />
                <span class="font-medium text-fg truncate">{{ workerName(ib.workerId) }} · {{ ib.remark }}</span>
              </div>
              <span class="font-mono text-[11px] text-fg-muted uppercase shrink-0">
                {{ ib.protocol }}:{{ ib.port }}
              </span>
            </label>
          </div>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="saving" type="button" variant="primary" @click="submitHost">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? '保存中...' : '保存并同步节点' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
