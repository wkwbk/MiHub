<script lang="ts" setup>
import { computed, inject } from 'vue';
import { routerKey } from 'vue-router';
import type { ProfileConfig } from '@/core/types.js';
import { Check, Eye, Pencil, Trash2, Users } from '@lucide/vue';
import { getItemTags } from '@/utils/tags.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import { useI18n } from '@/i18n/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { openContextMenu } from '@/composables/useContextMenu.js';

const { t } = useI18n();
const router = inject(routerKey, null);

function goToUsers() {
  if (router && typeof router.push === 'function') {
    void router.push({
      path: buildPanelPath('/subscriptions'),
      query: { tab: 'users', planId: props.profile.id },
    });
  }
}

const props = withDefaults(
  defineProps<{
    profile: ProfileConfig;
    isSorting?: boolean;
    isSelectionMode?: boolean;
    isSelected?: boolean;
    isHighlighted?: boolean;
  }>(),
  {
    isSorting: false,
    isSelectionMode: false,
    isSelected: false,
    isHighlighted: false,
  },
);

const emit = defineEmits<{
  delete: [];
  change: [profile: ProfileConfig];
  edit: [];
  preview: [];
  'filter-tag': [tag: string];
  'toggle-select': [];
}>();

const profileTags = computed(() => getItemTags(props.profile));
const visibleTags = computed(() => profileTags.value.slice(0, 2));
const overflowCount = computed(() => Math.max(0, profileTags.value.length - 2));

const subscriptionCount = computed(() =>
  Array.isArray(props.profile?.subscriptions) ? props.profile.subscriptions.length : 0,
);
const subProfileCount = computed(() =>
  Array.isArray(props.profile?.subProfiles) ? props.profile.subProfiles.length : 0,
);
const manualNodeCount = computed(() =>
  Array.isArray(props.profile?.manualNodes) ? props.profile.manualNodes.length : 0,
);
const isEnabled = computed(() => props.profile?.enabled !== false);
const userCount = computed(() => Math.max(0, Number(props.profile?.userCount ?? 0)));
const selfHostedEnabled = computed(() => Boolean(props.profile?.selfHostedSource?.enabled));
const selfHostedNodeCount = computed(() =>
  selfHostedEnabled.value ? Math.max(0, Number(props.profile?.selfHostedNodeCount || 0)) : 0,
);

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode || props.isSorting) return;
  openContextMenu(event, [
    {
      label: t('actions.previewNodes'),
      icon: Eye,
      action: () => emit('preview'),
    },
    {
      label: t('actions.edit'),
      icon: Pencil,
      action: () => emit('edit'),
    },
    { type: 'separator' },
    {
      label: t('actions.delete'),
      icon: Trash2,
      destructive: true,
      action: () => emit('delete'),
    },
  ]);
}
</script>

<template>
  <div
    :class="{ 'cursor-pointer': isSelectionMode }"
    class="group relative h-full hover:z-10"
    @click="isSelectionMode ? emit('toggle-select') : null"
    @contextmenu="handleCardContextMenu"
  >
    <div
      :class="[
        isSelectionMode && isSelected
          ? 'bezel-card-selected'
          : isHighlighted
            ? 'border-line-strong ring-2 ring-accent'
            : '',
        {
          'opacity-60': !isEnabled && !isSelectionMode,
        },
      ]"
      :data-profile-id="profile.id"
      class="bezel-card bezel-card-interactive flex h-full flex-col"
    >
      <div class="bezel-card-inner flex flex-1 flex-col overflow-hidden">
        <div class="p-3.5 pb-2.5 flex-1">
          <div class="flex items-center justify-between gap-2">
            <div class="flex min-w-0 flex-1 items-center gap-2">
              <div v-if="isSelectionMode" class="shrink-0">
                <div
                  :class="isSelected ? 'bg-accent border-accent text-accent-fg' : 'border-line-strong bg-transparent'"
                  class="w-4 h-4 rounded-sm border flex items-center justify-center transition-colors"
                >
                  <Check v-if="isSelected" class="h-3 w-3" stroke-width="3" />
                </div>
              </div>

              <h3 :title="profile.name" class="min-w-0 flex-1 truncate text-base font-semibold leading-snug text-fg">
                {{ profile.name }}
              </h3>
            </div>

            <div
              v-if="!isSelectionMode"
              class="shrink-0 flex items-center gap-0.5 opacity-100 md:opacity-75 md:group-hover:opacity-100 md:focus-within:opacity-100 transition-opacity duration-200"
            >
              <button
                :aria-label="t('actions.edit')"
                :title="t('actions.edit')"
                class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent hover:border-line-strong hover:bg-hover text-fg-muted hover:text-fg transition-colors"
                type="button"
                @click.stop="emit('edit')"
              >
                <Pencil class="w-4 h-4" />
              </button>
              <MoreActionsMenu
                :aria-label="t('actions.moreActions')"
                menu-width-class="w-40"
                trigger-class="h-7 w-7 border-transparent"
              >
                <template #menu>
                  <DropdownMenuItem data-testid="profile-menu-preview" @select="emit('preview')">
                    <Eye />
                    <span>{{ t('actions.previewNodes') }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem data-testid="profile-menu-delete" variant="destructive" @select="emit('delete')">
                    <Trash2 />
                    <span>{{ t('actions.delete') }}</span>
                  </DropdownMenuItem>
                </template>
              </MoreActionsMenu>
            </div>
          </div>

          <div class="mt-2 flex flex-wrap items-center gap-1.5">
            <span
              v-if="!isEnabled"
              class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-sm border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle shrink-0"></span>
              {{ t('profiles.disabled') }}
            </span>

            <button
              class="inline-flex h-5 items-center gap-1 shrink-0 rounded-sm border border-indigo-500/35 bg-indigo-500/10 px-2 text-xs font-medium leading-none text-indigo-600 dark:text-indigo-400 hover:bg-indigo-500/15 transition-colors cursor-pointer"
              data-testid="profile-member-count-badge"
              :title="t('profiles.viewBoundUsers')"
              type="button"
              @click.stop="goToUsers"
            >
              <Users class="h-3 w-3 shrink-0" />
              <span>{{ t('profiles.userCount', { count: userCount }) }}</span>
            </button>

            <div
              v-if="profileTags.length > 0"
              class="flex flex-wrap items-center gap-1.5"
              data-testid="profile-card-tags"
            >
              <button
                v-for="tag in visibleTags"
                :key="tag"
                :title="tag"
                class="inline-flex h-5 max-w-27.5 shrink-0 items-center rounded-sm border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
                data-testid="profile-tag-badge"
                type="button"
                @click.stop="emit('filter-tag', tag)"
              >
                <span class="truncate">{{ tag }}</span>
              </button>
              <span
                v-if="overflowCount > 0"
                :title="profileTags.join(', ')"
                class="inline-flex h-5 shrink-0 items-center rounded-sm border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-subtle"
              >
                +{{ overflowCount }}
              </span>
            </div>
          </div>
        </div>

        <div class="border-t border-line-subtle flex flex-wrap items-center justify-between gap-2 px-3.5 py-2 text-xs">
          <div class="flex min-w-0 flex-wrap items-center gap-1.5">
            <span class="font-mono text-fg" data-testid="profile-resource-counts">
              {{
                selfHostedEnabled
                  ? t('profiles.countsWithSelfHosted', {
                      selfHosted: selfHostedNodeCount,
                      subscriptions: subscriptionCount,
                      nodes: manualNodeCount,
                    })
                  : t('profiles.counts', {
                      subscriptions: subscriptionCount,
                      nodes: manualNodeCount,
                    })
              }}
            </span>
            <Badge v-if="subProfileCount > 0" size="sm" variant="default">
              {{ t('profileModal.subProfilesCountBadge', { count: subProfileCount }) }}
            </Badge>
          </div>
        </div>

        <div
          :class="{ 'pointer-events-none': isSelectionMode }"
          class="border-t border-line-subtle"
          data-testid="profile-card-switches"
        >
          <label
            class="flex min-w-0 cursor-pointer select-none items-center justify-between gap-2 px-3.5 py-2.5 transition-colors hover:bg-hover/40"
          >
            <span class="truncate text-xs font-medium text-fg-muted">{{ t('profiles.enabledStatus') }}</span>
            <Switch
              :aria-label="t('profiles.enabledStatus')"
              :model-value="isEnabled"
              class="shrink-0"
              data-testid="profile-enabled-switch"
              @update:model-value="(val) => emit('change', { ...profile, enabled: Boolean(val) })"
            />
          </label>
        </div>
      </div>

      <div :class="{ 'pointer-events-none': isSelectionMode }" class="bezel-card-tray flex-wrap">
        <div class="flex items-center gap-2">
          <button
            class="h-7 inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-card-inner px-3 text-xs font-medium text-fg transition-colors hover:bg-hover"
            data-testid="profile-card-preview-btn"
            @click="emit('preview')"
          >
            <Eye class="h-3.5 w-3.5 shrink-0" />
            {{ t('actions.previewNodes') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
