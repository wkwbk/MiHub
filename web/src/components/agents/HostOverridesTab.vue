<script setup lang="ts">
import { computed, ref } from 'vue';
import { Network, Pencil, Plus, Search, Trash2 } from '@lucide/vue';
import { request } from '@/lib/http.js';
import { Switch } from '@/components/ui/switch/index.js';
import type { HostOverrideSpec, InboundSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  hosts: HostOverrideSpec[];
  inbounds: InboundSpec[];
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  create: [];
  edit: [host: HostOverrideSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const searchQuery = ref('');
const togglingId = ref('');

function splitAddresses(raw: string): string[] {
  return String(raw || '')
    .split(/[\r\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function inboundLabel(id: string): string {
  const ib = props.inbounds.find((x) => x.id === id);
  if (!ib) return id;
  const wk = props.workers.find((w) => w.id === ib.workerId);
  return wk ? `${wk.name} · ${ib.remark}` : ib.remark;
}

const filteredHosts = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.hosts;
  return props.hosts.filter((h) => {
    const hay = `${h.remark} ${h.address} ${h.sni || ''} ${h.host || ''} ${(h.tags || []).join(' ')}`.toLowerCase();
    return hay.includes(q);
  });
});

async function toggleHost(h: HostOverrideSpec) {
  togglingId.value = h.id;
  try {
    const nextEnabled = !h.enabled;
    const res = await request<{ success: boolean; syncedCount?: number; removedCount?: number; error?: string }>(
      `/api/agent/hosts/${encodeURIComponent(h.id)}/toggle`,
      { method: 'POST', body: JSON.stringify({ enabled: nextEnabled }) },
    );
    if (res.success) {
      emit('flash', `端点覆写「${h.remark}」已${nextEnabled ? '启用' : '停用'}，节点池已同步更新`);
      emit('refresh');
    } else {
      emit('flash', res.error || '切换端点覆写状态失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteHost(h: HostOverrideSpec) {
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/hosts/${encodeURIComponent(h.id)}`,
      { method: 'DELETE' },
    );
    if (res.success) {
      emit('flash', `已删除端点覆写「${h.remark}」，关联节点已清理`);
      emit('refresh');
    } else {
      emit('flash', res.error || '删除端点覆写失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-3 text-xs">
    <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
      <div class="relative w-full sm:w-64">
        <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="searchQuery"
          type="text"
          placeholder="搜索备注 / 地址 / SNI / 标签..."
          class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
      </div>
      <button
        type="button"
        class="inline-flex h-8 px-3 w-full sm:w-auto sm:shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        新增端点覆写 (Host)
      </button>
    </div>

    <div
      v-if="filteredHosts.length === 0"
      class="py-12 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-elevated-card"
    >
      <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
        <Network class="h-5 w-5" />
      </div>
      <div class="space-y-1 max-w-lg">
        <p class="text-sm font-medium text-fg">
          {{ hosts.length === 0 ? '尚未配置外部端点覆写 (Hosts)' : '没有符合条件的端点覆写' }}
        </p>
        <p class="text-xs text-fg-muted leading-relaxed">
          在不改动服务器实际监听端口的前提下，为一个或多个入站绑定 Cloudflare CDN 优选 IP 列表、中转入口域名、自定义端口与 SNI/Host/Path，自动生成多条节点并同步至 MiHub 订阅池。
        </p>
      </div>
      <button
        v-if="hosts.length === 0"
        type="button"
        class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        添加第一个端点覆写
      </button>
    </div>

    <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
              <th class="py-2.5 px-3 font-medium">名称 / 标签</th>
              <th class="py-2.5 px-3 font-medium">绑定入站</th>
              <th class="py-2.5 px-3 font-medium">外部地址与端口</th>
              <th class="py-2.5 px-3 font-medium">参数覆写</th>
              <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">启用</th>
              <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="h in filteredHosts"
              :key="h.id"
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
              :class="h.enabled ? '' : 'opacity-65'"
            >
              <td class="py-2.5 px-3 min-w-[160px]">
                <div class="font-semibold text-fg">{{ h.remark }}</div>
                <div v-if="(h.tags || []).length > 0" class="flex flex-wrap gap-1 mt-1">
                  <span
                    v-for="tag in h.tags || []"
                    :key="tag"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset text-[10px] text-fg-muted"
                  >
                    {{ tag }}
                  </span>
                </div>
              </td>
              <td class="py-2.5 px-3">
                <div v-if="(h.inboundIds || []).length > 0" class="flex flex-wrap gap-1">
                  <span
                    v-for="ibId in h.inboundIds"
                    :key="ibId"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                  >
                    {{ inboundLabel(ibId) }}
                  </span>
                </div>
                <span v-else class="text-fg-muted">未绑定入站</span>
              </td>
              <td class="py-2.5 px-3 font-mono text-[11px]">
                <div class="text-fg">
                  {{ splitAddresses(h.address)[0] || '-' }}
                  <span v-if="h.port" class="text-fg-muted">:{{ h.port }}</span>
                  <span
                    v-if="splitAddresses(h.address).length > 1"
                    class="ml-1.5 inline-flex items-center px-1.5 py-0.5 rounded border border-line bg-hover text-[10px] text-fg"
                  >
                    共 {{ splitAddresses(h.address).length }} 个地址
                  </span>
                </div>
              </td>
              <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted space-x-1.5">
                <span v-if="h.security && h.security !== 'same'">sec:{{ h.security }}</span>
                <span v-if="h.sni">sni:{{ h.sni }}</span>
                <span v-if="h.host">host:{{ h.host }}</span>
                <span v-if="h.path">path:{{ h.path }}</span>
                <span v-if="h.fingerprint">fp:{{ h.fingerprint }}</span>
                <span v-if="!h.security && !h.sni && !h.host && !h.path && !h.fingerprint">-</span>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                <div class="flex items-center h-7">
                  <Switch
                    :model-value="h.enabled"
                    :disabled="togglingId === h.id"
                    :aria-label="`切换端点覆写 ${h.remark} 状态`"
                    @update:model-value="toggleHost(h)"
                  />
                </div>
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  @click="emit('edit', h)"
                >
                  <Pencil class="h-3 w-3" />
                  编辑
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  @click="deleteHost(h)"
                >
                  <Trash2 class="h-3 w-3" />
                  删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
