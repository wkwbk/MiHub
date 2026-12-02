<script setup lang="ts">
import { reactive, ref, watch } from 'vue';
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
  OUTBOUND_IP_STRATEGY_OPTIONS,
  OUTBOUND_PROTOCOL_OPTIONS,
  formatPublicHost,
  splitCommaList,
} from '../constants.js';
import type { GlobalOutboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingOutbound: GlobalOutboundSpec | null;
  workers: WorkerInfo[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const activeTab = ref<'config' | 'scope'>('config');
const inputMode = ref<'uri' | 'manual'>('uri');
const saving = ref(false);

const form = reactive({
  tag: '',
  remark: '',
  enabled: true,
  sourceUri: '',
  protocol: 'wireguard' as 'socks' | 'wireguard' | 'freedom' | 'blackhole',
  domainStrategy: 'auto',
  socksHost: '',
  socksPort: 1080,
  socksUser: '',
  socksPass: '',
  wgSecretKey: '',
  wgLocalAddress: '172.16.0.2/32',
  wgPeerPublicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
  wgEndpoint: 'engage.cloudflareclient.com:2408',
  wgReserved: '',
  applyAllWorkers: true,
  workerIds: [] as string[],
});

function initForm() {
  activeTab.value = 'config';
  const ob = props.editingOutbound;
  if (ob) {
    form.tag = ob.tag || '';
    form.remark = ob.remark || '';
    form.enabled = ob.enabled !== false;
    form.sourceUri = ob.sourceUri || '';
    form.domainStrategy = ob.domainStrategy || 'auto';
    form.applyAllWorkers = Boolean(ob.applyAllWorkers);
    form.workerIds = [...(ob.workerIds || [])];

    if (ob.sourceUri) {
      inputMode.value = 'uri';
    } else {
      inputMode.value = 'manual';
      const proto = ob.protocol;
      form.protocol =
        proto === 'socks' || proto === 'wireguard' || proto === 'freedom' || proto === 'blackhole'
          ? proto
          : 'socks';
      const settings = (ob.settings || {}) as Record<string, unknown>;
      if (proto === 'socks' && Array.isArray(settings.servers) && settings.servers.length > 0) {
        const srv = settings.servers[0] as Record<string, unknown>;
        form.socksHost = String(srv.address || '');
        form.socksPort = Number(srv.port || 1080);
        const users = Array.isArray(srv.users) ? srv.users : [];
        const u0 = (users[0] || {}) as Record<string, unknown>;
        form.socksUser = String(u0.user || '');
        form.socksPass = String(u0.pass || '');
      } else if (proto === 'wireguard') {
        form.wgSecretKey = String(settings.secretKey || '');
        const addrs = Array.isArray(settings.address) ? settings.address : [];
        form.wgLocalAddress = String(addrs[0] || '172.16.0.2/32');
        const peers = Array.isArray(settings.peers) ? settings.peers : [];
        const p0 = (peers[0] || {}) as Record<string, unknown>;
        form.wgPeerPublicKey = String(p0.publicKey || 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=');
        form.wgEndpoint = String(p0.endpoint || 'engage.cloudflareclient.com:2408');
        form.wgReserved = Array.isArray(settings.reserved) ? settings.reserved.join(',') : '';
      }
    }
    return;
  }

  inputMode.value = 'uri';
  form.tag = '';
  form.remark = '';
  form.enabled = true;
  form.sourceUri = '';
  form.protocol = 'wireguard';
  form.domainStrategy = 'auto';
  form.socksHost = '';
  form.socksPort = 1080;
  form.socksUser = '';
  form.socksPass = '';
  form.wgSecretKey = '';
  form.wgLocalAddress = '172.16.0.2/32';
  form.wgPeerPublicKey = 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=';
  form.wgEndpoint = 'engage.cloudflareclient.com:2408';
  form.wgReserved = '';
  form.applyAllWorkers = true;
  form.workerIds = [];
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

async function submitOutbound() {
  if (inputMode.value === 'uri' && !form.sourceUri.trim() && !props.editingOutbound) {
    emit('flash', '请粘贴节点分享链接（vless:// / vmess:// / trojan:// / socks5://）', true);
    activeTab.value = 'config';
    return;
  }

  saving.value = true;
  try {
    const body: Record<string, unknown> = {
      tag: form.tag.trim(),
      remark: form.remark.trim(),
      enabled: form.enabled,
      applyAllWorkers: form.applyAllWorkers,
      workerIds: form.applyAllWorkers ? [] : form.workerIds,
    };

    if (inputMode.value === 'uri' && form.sourceUri.trim()) {
      body.sourceUri = form.sourceUri.trim();
    } else {
      body.protocol = form.protocol;
      if (form.protocol === 'freedom') {
        body.domainStrategy = form.domainStrategy;
      } else if (form.protocol === 'socks') {
        body.settings = {
          servers: [
            {
              address: form.socksHost.trim(),
              port: Number(form.socksPort) || 1080,
              ...(form.socksUser.trim()
                ? { users: [{ user: form.socksUser.trim(), pass: form.socksPass }] }
                : {}),
            },
          ],
        };
      } else if (form.protocol === 'wireguard') {
        body.secretKey = form.wgSecretKey.trim();
        body.localAddress = form.wgLocalAddress.trim();
        body.peerPublicKey = form.wgPeerPublicKey.trim();
        body.endpoint = form.wgEndpoint.trim();
        const resNums = splitCommaList(form.wgReserved)
          .map((n) => Number(n))
          .filter((n) => Number.isInteger(n));
        if (resNums.length === 3) {
          body.reserved = resNums;
        }
      }
    }

    const editId = props.editingOutbound?.id;
    const url = editId ? `/api/agent/outbounds/${encodeURIComponent(editId)}` : '/api/agent/outbounds';
    const method = editId ? 'PUT' : 'POST';

    const res = await request<{ success: boolean; error?: string }>(url, {
      method,
      body: JSON.stringify(body),
    });
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? '已更新全局出站并同步下发至关联主机' : '已创建全局出站并同步下发至关联主机');
    } else {
      emit('flash', res.error || '保存全局出站失败', true);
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
        <DialogTitle>
          {{ editingOutbound ? `编辑全局出站 · ${editingOutbound.tag}` : '新建全局出站' }}
        </DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          定义一次 WARP / SOCKS5 / 上游落地出站，按需挂载到全网或多台指定主机
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <!-- Site-wide segmented modal tabs -->
        <Tabs :model-value="activeTab" @update:model-value="(val) => { activeTab = val as 'config' | 'scope'; }">
          <TabsList variant="modal">
            <TabsTrigger value="config" variant="modal">出站配置</TabsTrigger>
            <TabsTrigger value="scope" variant="modal">
              生效主机 ({{ form.applyAllWorkers ? '全部' : form.workerIds.length }})
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <!-- TAB: config -->
        <div v-if="activeTab === 'config'" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">启用状态</span>
            <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
              <Switch v-model="form.enabled" />
              <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">启用此全局出站</span>
            </label>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">配置方式</span>
            <Tabs :model-value="inputMode" @update:model-value="(val) => { inputMode = val as 'uri' | 'manual'; }">
              <TabsList class="w-fit" variant="modal">
                <TabsTrigger class="px-2.5" value="uri" variant="modal">链接导入</TabsTrigger>
                <TabsTrigger class="px-2.5" value="manual" variant="modal">手动 / WARP / SOCKS</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">Outbound Tag</span>
            <input
              v-model="form.tag"
              type="text"
              placeholder="如 warp-out 或 us-exit（不可为 direct / blocked）"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>

          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">备注</span>
            <input
              v-model="form.remark"
              type="text"
              placeholder="如 Cloudflare WARP 解锁出口"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>

          <template v-if="inputMode === 'uri'">
            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right pt-1.5">节点分享链接</span>
              <textarea
                v-model="form.sourceUri"
                rows="3"
                placeholder="粘贴 vless:// / vmess:// / trojan:// / socks5:// 落地节点链接"
                class="w-full p-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
              />
            </label>
          </template>

          <template v-else>
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">出站协议</span>
              <Select
                :model-value="form.protocol"
                @update:model-value="(val) => { form.protocol = String(val) as typeof form.protocol; }"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in OUTBOUND_PROTOCOL_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div v-if="form.protocol === 'freedom'" class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">IP 优先级策略</span>
              <Select v-model="form.domainStrategy">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in OUTBOUND_IP_STRATEGY_OPTIONS" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <template v-else-if="form.protocol === 'socks'">
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">SOCKS 地址</span>
                <div class="flex flex-col sm:flex-row gap-2">
                  <input v-model="form.socksHost" type="text" placeholder="服务器 IP / 域名" class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
                  <input v-model.number="form.socksPort" type="number" placeholder="端口" class="w-full sm:w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
                </div>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">认证信息</span>
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <input v-model="form.socksUser" type="text" placeholder="用户名（可选）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
                  <input v-model="form.socksPass" type="password" placeholder="密码（可选）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none" />
                </div>
              </div>
            </template>

            <template v-else-if="form.protocol === 'wireguard'">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">PrivateKey</span>
                <input v-model="form.wgSecretKey" type="text" placeholder="WireGuard 私钥 (secretKey)" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">Peer PublicKey</span>
                <input v-model="form.wgPeerPublicKey" type="text" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">本地地址</span>
                <input v-model="form.wgLocalAddress" type="text" placeholder="172.16.0.2/32" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">Endpoint</span>
                <input v-model="form.wgEndpoint" type="text" placeholder="engage.cloudflareclient.com:2408" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              </label>
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">Reserved</span>
                <input v-model="form.wgReserved" type="text" placeholder="WARP Reserved（可选，如 1,2,3）" class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none" />
              </label>
            </template>
          </template>
        </div>

        <!-- TAB: scope -->
        <div v-else class="space-y-3">
          <div class="rounded-md border border-line bg-inset/40 p-3 flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-fg">应用到全网全部主机</div>
              <div class="text-[11px] text-fg-muted mt-0.5">开启后所有当前主机与未来新接入的主机都会自动挂载该出站</div>
            </div>
            <Switch v-model="form.applyAllWorkers" aria-label="应用到全部主机" />
          </div>

          <div v-if="!form.applyAllWorkers" class="space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="text-fg-muted">选择要挂载此出站的主机 ({{ form.workerIds.length }}/{{ workers.length }})</span>
              <div class="flex items-center gap-2">
                <button type="button" class="text-[11px] text-fg-muted hover:text-fg hover:underline" @click="form.workerIds = workers.map((w) => w.id)">全选</button>
                <button type="button" class="text-[11px] text-fg-muted hover:text-fg hover:underline" @click="form.workerIds = []">清空</button>
              </div>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-56 overflow-y-auto">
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
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="saving" type="button" variant="primary" @click="submitOutbound">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? '保存中...' : '保存并同步主机' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
