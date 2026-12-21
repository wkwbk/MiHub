<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Network, Pencil, Plus, Search, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { deleteAgentHost, toggleAgentHost } from '@/lib/agent-api.js';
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

const { t } = useI18n();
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
    const res = await toggleAgentHost<{
      success: boolean;
      error?: string;
    }>(h.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.hosts.toggleSuccess', {
          remark: h.remark,
          action: nextEnabled ? t('agents.hosts.actionEnable') : t('agents.hosts.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.hosts.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteHost(h: HostOverrideSpec) {
  try {
    const res = await deleteAgentHost<{ success: boolean; error?: string }>(h.id);
    if (res.success) {
      emit('flash', t('agents.hosts.deleteSuccess', { remark: h.remark }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.hosts.deleteFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <div class="bezel-card">
      <div class="bezel-card-inner p-3.5 sm:p-4">
        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5">
          <div class="relative w-full sm:w-64">
            <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              v-model="searchQuery"
              :placeholder="t('agents.hosts.searchPlaceholder')"
              class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
              type="text"
            />
          </div>
          <button
            class="inline-flex h-8 px-3 w-full sm:w-auto sm:shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
            type="button"
            @click="emit('create')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.hosts.createHost') }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="filteredHosts.length === 0" class="bezel-card">
      <div class="bezel-card-inner py-12 px-4 flex flex-col items-center justify-center text-center gap-3">
        <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
          <Network class="h-5 w-5" />
        </div>
        <div class="space-y-1 max-w-lg">
          <p class="text-sm font-medium text-fg">
            {{ hosts.length === 0 ? t('agents.hosts.emptyNoHosts') : t('agents.hosts.emptyNoMatch') }}
          </p>
          <p class="text-xs text-fg-muted leading-relaxed">
            {{ t('agents.hosts.emptyDesc') }}
          </p>
        </div>
        <button
          v-if="hosts.length === 0"
          class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          type="button"
          @click="emit('create')"
        >
          <Plus class="h-3.5 w-3.5" />
          {{ t('agents.hosts.createFirstHost') }}
        </button>
      </div>
    </div>

    <div v-else class="bezel-card overflow-hidden">
      <div class="bezel-card-inner overflow-hidden">
        <div class="overflow-x-auto">
        <table class="w-full text-left text-xs border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
              <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colNameTags') }}</th>
              <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colBoundInbounds') }}</th>
              <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colExternalAddr') }}</th>
              <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colOverrides') }}</th>
              <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.hosts.colEnabled') }}</th>
              <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">{{ t('agents.hosts.colActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="h in filteredHosts"
              :key="h.id"
              :class="h.enabled ? '' : 'opacity-65'"
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
            >
              <td class="py-2.5 px-3 min-w-40">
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
                <span v-else class="text-fg-muted">{{ t('agents.hosts.unboundInbound') }}</span>
              </td>
              <td class="py-2.5 px-3 font-mono text-[11px]">
                <div class="text-fg">
                  {{ splitAddresses(h.address)[0] || '-' }}
                  <span v-if="h.port" class="text-fg-muted">:{{ h.port }}</span>
                  <span
                    v-if="splitAddresses(h.address).length > 1"
                    class="ml-1.5 inline-flex items-center px-1.5 py-0.5 rounded border border-line bg-hover text-[10px] text-fg"
                  >
                    {{ t('agents.hosts.addressCount', { count: splitAddresses(h.address).length }) }}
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
                    :aria-label="t('agents.hosts.toggleAria', { remark: h.remark })"
                    :disabled="togglingId === h.id"
                    :model-value="h.enabled"
                    @update:model-value="toggleHost(h)"
                  />
                </div>
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                  type="button"
                  @click="emit('edit', h)"
                >
                  <Pencil class="h-3 w-3" />
                  {{ t('agents.hosts.edit') }}
                </button>
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                  type="button"
                  @click="deleteHost(h)"
                >
                  <Trash2 class="h-3 w-3" />
                  {{ t('agents.hosts.delete') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      </div>
    </div>
  </div>
</template>
