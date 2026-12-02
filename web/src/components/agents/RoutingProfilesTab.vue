<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  Compass,
  Copy,
  GitFork,
  Pencil,
  Plus,
  Route,
  Search,
  Sparkles,
  Trash2,
} from '@lucide/vue';
import { request } from '@/lib/http.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import BalancersPanel from './BalancersPanel.vue';
import RouteTesterPanel from './RouteTesterPanel.vue';
import type { BalancerSpec, InboundSpec, ObservatoryConfig, RoutingProfileSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  profiles: RoutingProfileSpec[];
  workers: WorkerInfo[];
  inbounds?: InboundSpec[];
  balancers?: BalancerSpec[];
  observatory?: ObservatoryConfig;
}>();

const emit = defineEmits<{
  create: [];
  edit: [profile: RoutingProfileSpec];
  clone: [profile: RoutingProfileSpec];
  'create-balancer': [];
  'edit-balancer': [balancer: BalancerSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const subTab = ref<'profiles' | 'balancers' | 'tester'>('profiles');
const searchQuery = ref('');
const rulesModalProfileId = ref('');
const togglingId = ref('');
const presetBusy = ref(false);

const rulesModalProfile = computed(() => props.profiles.find((rp) => rp.id === rulesModalProfileId.value) || null);

const filteredProfiles = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.profiles;
  return props.profiles.filter((rp) => {
    const hay = `${rp.name} ${rp.description || ''}`.toLowerCase();
    return hay.includes(q);
  });
});

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function openRulesModal(rp: RoutingProfileSpec) {
  rulesModalProfileId.value = rp.id;
}

async function createFromPreset(preset: 'basic-guard' | 'ai-streaming' | 'block-cn') {
  presetBusy.value = true;
  try {
    const res = await request<{ success: boolean; profile?: RoutingProfileSpec; error?: string }>(
      '/api/agent/routing-profiles',
      {
        method: 'POST',
        body: JSON.stringify({
          preset,
          applyAllWorkers: true,
        }),
      },
    );
    if (res.success) {
      emit('flash', `已创建预设策略集「${res.profile?.name || preset}」并应用至全网主机`);
      emit('refresh');
    } else {
      emit('flash', res.error || '创建预设策略集失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    presetBusy.value = false;
  }
}

async function toggleProfile(rp: RoutingProfileSpec) {
  togglingId.value = rp.id;
  try {
    const nextEnabled = !rp.enabled;
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/routing-profiles/${encodeURIComponent(rp.id)}/toggle`,
      { method: 'POST', body: JSON.stringify({ enabled: nextEnabled }) },
    );
    if (res.success) {
      emit('flash', `策略集「${rp.name}」已${nextEnabled ? '启用' : '停用'}，关联主机配置已更新`);
      emit('refresh');
    } else {
      emit('flash', res.error || '切换策略集状态失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteProfile(rp: RoutingProfileSpec) {
  try {
    const res = await request<{ success: boolean; error?: string }>(
      `/api/agent/routing-profiles/${encodeURIComponent(rp.id)}`,
      { method: 'DELETE' },
    );
    if (res.success) {
      emit('flash', `已删除路由策略集「${rp.name}」，关联主机配置已更新`);
      emit('refresh');
    } else {
      emit('flash', res.error || '删除策略集失败', true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-3 text-xs">
    <!-- Sub-tab Switcher: Profiles | Balancers & Observatory | Route Tester -->
    <div class="border-b border-line pb-2.5">
      <div
        class="flex w-full sm:inline-flex sm:w-auto max-w-full items-center gap-1 overflow-x-auto no-scrollbar rounded-md border border-line bg-inset p-0.5"
        data-testid="routing-subtabs"
      >
        <button
          type="button"
          class="inline-flex h-7 px-3 items-center gap-1.5 whitespace-nowrap shrink-0 rounded-sm text-xs font-medium transition-colors"
          :class="subTab === 'profiles' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'"
          @click="subTab = 'profiles'"
        >
          <Route class="h-3.5 w-3.5 shrink-0" /> 路由策略集 ({{ profiles.length }})
        </button>
        <button
          type="button"
          class="inline-flex h-7 px-3 items-center gap-1.5 whitespace-nowrap shrink-0 rounded-sm text-xs font-medium transition-colors"
          :class="subTab === 'balancers' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'"
          @click="subTab = 'balancers'"
        >
          <GitFork class="h-3.5 w-3.5 shrink-0" /> 负载均衡 & 观测器 ({{ (balancers || []).length }})
        </button>
        <button
          type="button"
          class="inline-flex h-7 px-3 items-center gap-1.5 whitespace-nowrap shrink-0 rounded-sm text-xs font-medium transition-colors"
          :class="subTab === 'tester' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'"
          @click="subTab = 'tester'"
        >
          <Compass class="h-3.5 w-3.5 shrink-0" /> 路由测试器
        </button>
      </div>
    </div>

    <BalancersPanel
      v-if="subTab === 'balancers'"
      :balancers="balancers || []"
      :observatory="
        observatory || {
          enabled: false,
          probeUrl: 'https://www.gstatic.com/generate_204',
          probeInterval: '1m',
          enableConcurrency: false,
        }
      "
      :workers="workers"
      @create="emit('create-balancer')"
      @edit="(b: BalancerSpec) => emit('edit-balancer', b)"
      @refresh="emit('refresh')"
      @flash="(m: string, e?: boolean) => emit('flash', m, e)"
    />

    <RouteTesterPanel
      v-else-if="subTab === 'tester'"
      :workers="workers"
      :inbounds="inbounds || []"
      @flash="(m: string, e?: boolean) => emit('flash', m, e)"
    />

    <template v-else>
      <!-- Top Filter + Preset Bar -->
    <div class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-2.5" data-testid="routing-toolbar">
      <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2 lg:flex-1 lg:min-w-0">
        <div class="relative w-full sm:w-60">
          <Search class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="搜索策略集名称 / 描述..."
            class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          />
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="presetBusy"
            @click="createFromPreset('basic-guard')"
          >
            <Sparkles class="h-3.5 w-3.5" />
            + 防滥用安全集
          </button>
          <button
            type="button"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="presetBusy"
            @click="createFromPreset('ai-streaming')"
          >
            + AI / 流媒体分流
          </button>
          <button
            type="button"
            class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
            :disabled="presetBusy"
            @click="createFromPreset('block-cn')"
          >
            + 屏蔽回国流量
          </button>
        </div>
      </div>

      <button
        type="button"
        class="inline-flex h-8 px-3 w-full sm:w-auto lg:shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        新建策略集
      </button>
    </div>

    <!-- Empty State -->
    <div
      v-if="filteredProfiles.length === 0"
      class="py-12 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-elevated-card"
    >
      <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
        <Route class="h-5 w-5" />
      </div>
      <div class="space-y-1 max-w-md">
        <p class="text-sm font-medium text-fg">
          {{ profiles.length === 0 ? '尚未创建全局路由策略集' : '没有符合条件的策略集' }}
        </p>
        <p class="text-xs text-fg-muted leading-relaxed">
          将常用分流/屏蔽规则整理成可复用策略集，按优先级自动编译下发到全网或多台主机；若规则引用的全局出站未挂载到某台主机，Master 会自动安全跳过。
        </p>
      </div>
      <button
        v-if="profiles.length === 0"
        type="button"
        class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
        @click="emit('create')"
      >
        <Plus class="h-3.5 w-3.5" />
        创建第一个策略集
      </button>
    </div>

    <!-- Routing Profiles Table -->
    <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs border-collapse">
          <thead>
            <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
              <th class="py-2.5 px-3 font-medium">策略集名称</th>
              <th class="py-2.5 px-3 font-medium whitespace-nowrap">规则数</th>
              <th class="py-2.5 px-3 font-medium whitespace-nowrap">优先级</th>
              <th class="py-2.5 px-3 font-medium">生效主机</th>
              <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">启用</th>
              <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="rp in filteredProfiles"
              :key="rp.id"
              class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
              :class="rp.enabled ? '' : 'opacity-65'"
            >
              <td class="py-2.5 px-3 min-w-[180px]">
                <div class="flex flex-col gap-0.5">
                  <button
                    type="button"
                    class="font-semibold text-fg hover:underline text-left w-fit"
                    title="查看策略集规则明细"
                    @click="openRulesModal(rp)"
                  >
                    {{ rp.name }}
                  </button>
                  <span v-if="rp.description" class="text-[11px] text-fg-muted">
                    {{ rp.description }}
                  </span>
                </div>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap">
                <button
                  type="button"
                  class="inline-flex items-center px-2 py-0.5 rounded-md border border-line bg-inset/60 font-mono text-fg hover:border-line-strong hover:bg-hover transition-colors"
                  title="查看规则明细"
                  @click="openRulesModal(rp)"
                >
                  {{ (rp.rules || []).length }} 条
                </button>
              </td>
              <td class="py-2.5 px-3 font-mono text-fg-muted whitespace-nowrap">
                {{ rp.priority }}
              </td>
              <td class="py-2.5 px-3">
                <span
                  v-if="rp.applyAllWorkers"
                  class="inline-flex items-center px-2 py-0.5 rounded-md border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                >
                  全网主机 ({{ workers.length }})
                </span>
                <div v-else-if="(rp.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                  <span
                    v-for="wid in rp.workerIds || []"
                    :key="wid"
                    class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                  >
                    {{ workerNameById(wid) }}
                  </span>
                </div>
                <span v-else class="text-fg-muted">未挂载任何主机</span>
              </td>
              <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                <div class="flex items-center h-7">
                  <Switch
                    :model-value="rp.enabled"
                    :disabled="togglingId === rp.id"
                    :aria-label="`切换策略集 ${rp.name} 状态`"
                    @update:model-value="toggleProfile(rp)"
                  />
                </div>
              </td>
              <td class="py-2.5 px-3 text-right whitespace-nowrap">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                    @click="emit('edit', rp)"
                  >
                    <Pencil class="h-3 w-3" />
                    编辑
                  </button>
                  <MoreActionsMenu
                    trigger-class="h-7 w-7 border-line"
                    menu-width-class="w-40"
                    :aria-label="`策略集 ${rp.name} 更多操作`"
                  >
                    <template #menu="{ close }">
                      <button
                        type="button"
                        class="more-menu-item"
                        @click="
                          close();
                          emit('clone', rp);
                        "
                      >
                        <Copy />
                        克隆策略集
                      </button>
                      <div class="more-menu-separator" />
                      <button
                        type="button"
                        class="more-menu-item more-menu-item-destructive"
                        @click="
                          close();
                          deleteProfile(rp);
                        "
                      >
                        <Trash2 />
                        删除策略集
                      </button>
                    </template>
                  </MoreActionsMenu>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Routing Profile Rules Detail Modal -->
    <Dialog
      :open="Boolean(rulesModalProfile)"
      @update:open="(val) => { if (!val) rulesModalProfileId = ''; }"
    >
      <DialogContent :aria-describedby="undefined" size="2xl">
        <DialogHeader>
          <div v-if="rulesModalProfile" class="flex flex-wrap items-center justify-between gap-2.5 pr-1">
            <div class="min-w-0">
              <div class="flex items-center gap-2 flex-wrap">
                <DialogTitle class="truncate">{{ rulesModalProfile.name }}</DialogTitle>
                <span
                  class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px]"
                  :class="
                    rulesModalProfile.enabled
                      ? 'bg-status-success-bg text-status-success border-status-success-border'
                      : 'bg-hover text-fg-muted border-line'
                  "
                >
                  {{ rulesModalProfile.enabled ? '已启用' : '已停用' }}
                </span>
              </div>
              <p class="text-xs text-fg-muted mt-0.5">
                优先级 {{ rulesModalProfile.priority }} · 共 {{ (rulesModalProfile.rules || []).length }} 条规则
                <span v-if="rulesModalProfile.description" class="ml-1.5">· {{ rulesModalProfile.description }}</span>
              </p>
            </div>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
              @click="
                const target = rulesModalProfile;
                rulesModalProfileId = '';
                emit('edit', target);
              "
            >
              <Pencil class="h-3 w-3" />
              编辑策略集
            </button>
          </div>
          <DialogTitle v-else class="sr-only">策略集规则详情</DialogTitle>
        </DialogHeader>

        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <div v-if="rulesModalProfile">
            <div
              v-if="(rulesModalProfile.rules || []).length === 0"
              class="modal-inset-surface rounded-md p-6 text-center space-y-2.5 text-xs text-fg-muted"
            >
              <p>该策略集暂无规则，点击编辑添加规则明细。</p>
            </div>
            <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
              <div class="overflow-x-auto">
                <table class="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                      <th class="py-2 px-3 font-medium">备注</th>
                      <th class="py-2 px-3 font-medium">匹配条件</th>
                      <th class="py-2 px-3 font-medium">目标出站</th>
                      <th class="py-2 px-3 font-medium">状态</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="r in rulesModalProfile.rules || []"
                      :key="r.id"
                      class="border-b border-line/60 last:border-0 hover:bg-hover/40 transition-colors"
                    >
                      <td class="py-2 px-3 font-medium text-fg">{{ r.remark || r.id }}</td>
                      <td class="py-2 px-3 font-mono text-[11px] text-fg-muted space-x-1.5">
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
                      <td class="py-2 px-3 whitespace-nowrap">
                        <span
                          class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px]"
                          :class="
                            r.enabled
                              ? 'bg-status-success-bg text-status-success border-status-success-border'
                              : 'bg-hover text-fg-muted border-line'
                          "
                        >
                          {{ r.enabled ? '启用' : '停用' }}
                        </span>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="rulesModalProfileId = ''">关闭</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
    </template>
  </div>
</template>
