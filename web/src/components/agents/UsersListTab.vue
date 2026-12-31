<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Activity, BarChart3, Copy, Link2, Pencil, Plus, RotateCcw, Trash2, Users, WifiOff } from '@lucide/vue';
import type { InboundSpec, UserSpec, WorkerInfo } from '@/core/agent-types.js';
import { deleteAgentUser, kickAgentUser, resetAgentUserTraffic, toggleAgentUser } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { openContextMenu, type ContextMenuItem } from '@/composables/useContextMenu.js';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import TrafficPair from '@/components/shared/TrafficPair.vue';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';

const props = withDefaults(
  defineProps<{
    users: UserSpec[];
    workers: WorkerInfo[];
    inbounds: InboundSpec[];
    loading?: boolean;
  }>(),
  {
    loading: false,
  },
);

const emit = defineEmits<{
  create: [];
  edit: [user: UserSpec];
  links: [user: UserSpec];
  traffic: [user: UserSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const { t, locale } = useI18n();
const searchQuery = ref('');
const tagFilter = ref('');
const busyId = ref('');

const allTags = computed(() => {
  const set = new Set<string>();
  for (const u of props.users) {
    for (const tag of u.tags || []) {
      const clean = String(tag || '').trim();
      if (clean) set.add(clean);
    }
  }
  return Array.from(set).sort((a, b) => a.localeCompare(b));
});

const filteredUsers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  const tag = tagFilter.value.trim().toLowerCase();
  return props.users.filter((u) => {
    if (tag && !(u.tags || []).some((x) => x.toLowerCase() === tag)) {
      return false;
    }
    if (q) {
      const hay = `${u.email} ${u.note || ''} ${u.id} ${(u.tags || []).join(' ')}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

function usedBytes(u: UserSpec): number {
  return (u.up || 0) + (u.down || 0);
}

function quotaPercent(u: UserSpec): number {
  if (!u.totalGB || u.totalGB <= 0) return 0;
  return Math.min(100, Math.round((usedBytes(u) / u.totalGB) * 100));
}

function formatExpiry(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return t('members.expiryNever');
  try {
    return new Date(tsMs).toLocaleDateString(locale.value);
  } catch {
    return '-';
  }
}

async function handleToggle(u: UserSpec) {
  if (busyId.value) return;
  busyId.value = u.id;
  try {
    const next = !u.enable;
    const res = await toggleAgentUser(u.id, next);
    if (!res.success) {
      emit('flash', res.error || t('agents.users.actionFailed'), true);
      return;
    }
    emit('flash', next ? t('members.toastEnabled') : t('members.toastDisabled'));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.users.actionFailed'), true);
  } finally {
    busyId.value = '';
  }
}

async function handleCopyAllLinks(u: UserSpec) {
  const urls = (u.links || []).map((l) => l.shareLink).filter((s): s is string => Boolean(s));
  if (urls.length === 0) {
    emit('flash', t('agents.users.noLinksToCopy'), true);
    return;
  }
  const ok = await copyTextToClipboard(urls.join('\n'));
  emit('flash', ok ? t('agents.users.copiedAllLinks', { count: urls.length }) : t('members.toastCopyFailed'), !ok);
}

async function confirmResetTraffic(u: UserSpec) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('members.resetTrafficConfirmTitle'),
    message: t('members.resetTrafficConfirmMessage', { email: u.email }),
    confirmText: t('members.resetTrafficConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'warning',
  });
  if (!confirmed) return;
  busyId.value = u.id;
  try {
    const res = await resetAgentUserTraffic(u.id);
    if (!res.success) {
      emit('flash', res.error || t('members.toastResetFailed'), true);
      return;
    }
    emit('flash', t('members.toastResetSuccess', { email: u.email }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('members.toastResetFailed'), true);
  } finally {
    busyId.value = '';
  }
}

async function confirmKick(u: UserSpec) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('members.kickConfirmTitle'),
    message: t('members.kickConfirmMessage', { email: u.email }),
    confirmText: t('members.kickConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'warning',
  });
  if (!confirmed) return;
  busyId.value = u.id;
  try {
    const res = await kickAgentUser(u.id);
    if (!res.success) {
      emit('flash', res.error || t('members.toastKickFailed'), true);
      return;
    }
    emit('flash', t('members.toastKickSuccess', { count: res.kickedWorkers ?? 0 }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('members.toastKickFailed'), true);
  } finally {
    busyId.value = '';
  }
}

async function confirmDelete(u: UserSpec) {
  if (busyId.value) return;
  const confirmed = await confirmAction({
    title: t('agents.users.deleteConfirmTitle'),
    message: t('agents.users.deleteConfirmMessage', { email: u.email }),
    confirmText: t('members.deleteConfirmBtn'),
    cancelText: t('members.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;
  busyId.value = u.id;
  try {
    const res = await deleteAgentUser(u.id);
    if (!res.success) {
      emit('flash', res.error || t('members.toastDeleteFailed'), true);
      return;
    }
    emit('flash', t('members.toastDeleteSuccess', { email: u.email }));
    emit('refresh');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('members.toastDeleteFailed'), true);
  } finally {
    busyId.value = '';
  }
}

function handleUserContextMenu(event: MouseEvent, u: UserSpec): void {
  const isBusy = busyId.value === u.id;
  const hasLinks = Boolean(u.links && u.links.length > 0);
  const menuItems: ContextMenuItem[] = [
    {
      label: t('agents.users.viewLinks'),
      icon: Link2,
      disabled: !hasLinks,
      action: () => emit('links', u),
    },
    {
      label: t('agents.users.copyAllLinks'),
      icon: Copy,
      disabled: !hasLinks,
      action: () => handleCopyAllLinks(u),
    },
    {
      label: t('members.trafficHistoryAria'),
      icon: BarChart3,
      action: () => emit('traffic', u),
    },
    {
      label: t('actions.edit'),
      icon: Pencil,
      action: () => emit('edit', u),
    },
    { type: 'separator' },
    {
      label: t('members.resetTraffic'),
      icon: RotateCcw,
      disabled: isBusy,
      action: () => confirmResetTraffic(u),
    },
    {
      label: t('members.kickOffline'),
      icon: WifiOff,
      disabled: isBusy,
      action: () => confirmKick(u),
    },
    { type: 'separator' },
    {
      label: t('actions.delete'),
      icon: Trash2,
      destructive: true,
      disabled: isBusy,
      action: () => confirmDelete(u),
    },
  ];
  openContextMenu(event, menuItems);
}
</script>

<template>
  <div class="w-full space-y-4 text-xs" data-testid="agent-users-tab">
    <TabSkeleton v-if="loading && users.length === 0" :label="t('common.loading')" variant="table" />

    <template v-else>
      <PanelHeaderCard :subtitle="t('agents.users.subtitle')" :title="t('agents.users.title')">
        <template #meta>
          <Badge class="px-2 font-mono" size="sm" variant="default">
            {{ users.length }}
          </Badge>
        </template>

        <template #actions>
          <Button data-testid="agent-users-create-btn" size="sm" type="button" @click="emit('create')">
            <Plus class="h-3.5 w-3.5" />
            <span>{{ t('agents.users.createBtn') }}</span>
          </Button>
        </template>

        <template #tray>
          <div class="bezel-card-filter-tray">
            <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2">
              <SearchInput
                v-model="searchQuery"
                :clear-label="t('actions.clearSearch')"
                :count-text="`${filteredUsers.length}/${users.length}`"
                :placeholder="t('agents.users.searchPlaceholder')"
                class="w-full sm:w-64"
                size="sm"
              />
              <div v-if="allTags.length > 0" class="flex flex-wrap items-center gap-1.5">
                <FilterChip :active="tagFilter === ''" size="sm" variant="subtle" @click="tagFilter = ''">
                  {{ t('members.kindAll') }}
                </FilterChip>
                <FilterChip
                  v-for="tag in allTags"
                  :key="tag"
                  :active="tagFilter === tag"
                  size="sm"
                  variant="subtle"
                  @click="tagFilter = tagFilter === tag ? '' : tag"
                >
                  #{{ tag }}
                </FilterChip>
              </div>
            </div>
          </div>
        </template>
      </PanelHeaderCard>

      <div v-if="filteredUsers.length === 0" class="bezel-card" data-testid="agent-users-empty">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :description="users.length === 0 ? t('agents.users.emptyDesc') : t('members.emptyNoMatchDesc')"
            :title="users.length === 0 ? t('agents.users.emptyTitle') : t('members.emptyNoMatchTitle')"
            size="md"
          >
            <template #icon>
              <Users aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
            </template>
            <Button v-if="users.length === 0" size="sm" type="button" @click="emit('create')">
              <Plus class="h-3.5 w-3.5" />
              <span>{{ t('agents.users.createBtn') }}</span>
            </Button>
            <Button
              v-else
              size="sm"
              type="button"
              variant="secondary"
              @click="
                searchQuery = '';
                tagFilter = '';
              "
            >
              {{ t('members.resetFilters') }}
            </Button>
          </EmptyState>
        </div>
      </div>

      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div class="overflow-x-auto">
            <table class="w-full text-left text-xs border-collapse" data-testid="agent-users-table">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.users.colUser') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colOnline') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colNodes') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colTraffic') }}</th>
                  <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.users.colExpiry') }}</th>
                  <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.inbounds.colEnabled') }}</th>
                  <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.inbounds.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="u in filteredUsers"
                  :key="u.id"
                  :class="u.enable ? '' : 'opacity-65'"
                  :data-testid="`agent-user-row-${u.id}`"
                  class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
                  @contextmenu="handleUserContextMenu($event, u)"
                >
                  <!-- Col 1: User / Note / Tags -->
                  <td class="py-2.5 px-3 min-w-44">
                    <div class="flex items-center gap-2 min-w-0">
                      <span
                        :class="u.online ? 'bg-emerald-500 animate-pulse' : u.enable ? 'bg-fg-subtle' : 'bg-red-500'"
                        class="h-2 w-2 rounded-full shrink-0"
                      />
                      <span :title="u.email" class="font-semibold text-fg truncate">{{ u.email }}</span>
                      <Badge v-if="u.quotaDisabled" class="shrink-0" size="2xs" variant="danger">
                        {{ t('agents.users.quotaExhaustedBadge') }}
                      </Badge>
                    </div>
                    <div
                      v-if="u.note || (u.tags && u.tags.length > 0)"
                      class="mt-1 flex flex-wrap items-center gap-1.5 pl-4"
                    >
                      <span v-if="u.note" :title="u.note" class="max-w-48 truncate text-[11px] text-fg-subtle">
                        {{ u.note }}
                      </span>
                      <Badge v-for="tag in (u.tags || []).slice(0, 3)" :key="tag" size="2xs" variant="muted">
                        #{{ tag }}
                      </Badge>
                    </div>
                  </td>

                  <!-- Col 2: Online Status -->
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <div class="flex items-center gap-1.5">
                      <Badge v-if="u.online" class="px-1.5" size="xs" variant="success">
                        <Activity class="h-3 w-3" />
                        <span>{{
                          u.onlineIps?.length
                            ? t('members.onlineBadgeWithIps', { count: u.onlineIps.length })
                            : t('members.onlineBadge')
                        }}</span>
                      </Badge>
                      <span v-else class="text-fg-subtle">-</span>
                      <span v-if="u.maxOnlineIps" class="font-mono text-[11px] text-fg-subtle">
                        {{ t('members.maxIpsLabel', { count: u.maxOnlineIps }) }}
                      </span>
                    </div>
                  </td>

                  <!-- Col 3: Authorized Nodes -->
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <button
                      v-if="u.scope?.enabled && (u.links?.length || 0) > 0"
                      class="inline-flex h-6 items-center gap-1 rounded-sm border border-status-info-border bg-status-info-bg px-2 text-[11px] font-medium text-status-info hover:opacity-85 transition-opacity cursor-pointer"
                      data-testid="agent-user-node-count"
                      type="button"
                      @click="emit('links', u)"
                    >
                      <Link2 class="h-3 w-3 shrink-0" />
                      <span>{{ t('agents.users.nodeCountBadge', { count: u.nodeCount || 0 }) }}</span>
                    </button>
                    <Badge
                      v-else
                      :variant="u.scope?.enabled && (u.nodeCount || 0) > 0 ? 'info' : 'warning'"
                      data-testid="agent-user-node-count"
                      size="xs"
                    >
                      {{
                        u.scope?.enabled
                          ? t('agents.users.nodeCountBadge', { count: u.nodeCount || 0 })
                          : t('agents.users.scopeUnassignedBadge')
                      }}
                    </Badge>
                  </td>

                  <!-- Col 4: Traffic / Quota -->
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <div class="space-y-1 font-mono text-[11px] tabular-nums min-w-44">
                      <div class="flex items-center gap-1.5">
                        <span class="font-medium text-fg">{{ formatBytes(usedBytes(u)) }}</span>
                        <span class="text-fg-subtle">
                          / {{ u.totalGB > 0 ? formatBytes(u.totalGB) : t('members.unlimited') }}
                        </span>
                        <TrafficPair
                          :down="formatBytes(u.down || 0)"
                          :up="formatBytes(u.up || 0)"
                          class="ml-1 text-[11px] text-fg-subtle"
                          density="compact"
                          icon-class="text-fg-subtle"
                        />
                      </div>
                      <div v-if="u.totalGB > 0" class="flex items-center gap-2">
                        <div class="h-1 w-28 rounded-full bg-line overflow-hidden">
                          <div
                            :class="
                              quotaPercent(u) >= 95
                                ? 'bg-red-500'
                                : quotaPercent(u) >= 80
                                  ? 'bg-amber-500'
                                  : 'bg-emerald-500'
                            "
                            :style="{ width: `${quotaPercent(u)}%` }"
                            class="h-full rounded-full transition-all duration-300"
                          />
                        </div>
                        <span class="text-[10px] text-fg-muted">{{ quotaPercent(u) }}%</span>
                      </div>
                    </div>
                  </td>

                  <!-- Col 5: Expiry / Reset -->
                  <td class="py-2.5 px-3 whitespace-nowrap">
                    <div class="font-mono text-[11px] text-fg-muted">{{ formatExpiry(u.expiryTime) }}</div>
                    <div v-if="u.resetDay" class="font-mono text-[10px] text-fg-subtle">
                      {{ t('members.resetDayLabel', { day: u.resetDay }) }}
                    </div>
                  </td>

                  <!-- Col 6: Enabled -->
                  <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                    <div class="flex items-center h-7">
                      <Switch
                        :aria-label="t('members.toggleAria', { email: u.email })"
                        :disabled="busyId === u.id"
                        :model-value="u.enable"
                        @update:model-value="handleToggle(u)"
                      />
                    </div>
                  </td>

                  <!-- Col 7: Actions -->
                  <td class="py-2.5 px-3 text-right whitespace-nowrap">
                    <div class="flex items-center justify-end gap-1.5">
                      <button
                        :disabled="!u.links || u.links.length === 0"
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-40 cursor-pointer"
                        data-testid="agent-user-links-btn"
                        type="button"
                        @click="emit('links', u)"
                      >
                        <Link2 class="h-3 w-3" />
                        <span>{{ t('agents.users.viewLinks') }}</span>
                      </button>
                      <button
                        class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        data-testid="agent-user-edit-btn"
                        type="button"
                        @click="emit('edit', u)"
                      >
                        <Pencil class="h-3 w-3" />
                        <span>{{ t('actions.edit') }}</span>
                      </button>
                      <MoreActionsMenu
                        :aria-label="t('actions.moreActions')"
                        menu-width-class="w-40"
                        trigger-class="h-7 w-7"
                      >
                        <template #menu>
                          <DropdownMenuItem @select="emit('traffic', u)">
                            <BarChart3 />
                            <span>{{ t('members.trafficHistoryAria') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            :disabled="!u.links || u.links.length === 0"
                            @select="handleCopyAllLinks(u)"
                          >
                            <Copy />
                            <span>{{ t('agents.users.copyAllLinks') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuItem :disabled="busyId === u.id" @select="confirmResetTraffic(u)">
                            <RotateCcw />
                            <span>{{ t('members.resetTraffic') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuItem :disabled="busyId === u.id" @select="confirmKick(u)">
                            <WifiOff />
                            <span>{{ t('members.kickOffline') }}</span>
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            :disabled="busyId === u.id"
                            variant="destructive"
                            @select="confirmDelete(u)"
                          >
                            <Trash2 />
                            <span>{{ t('actions.delete') }}</span>
                          </DropdownMenuItem>
                        </template>
                      </MoreActionsMenu>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
