<script lang="ts" setup>
import { computed } from 'vue';
import type { ProfileConfig } from '@/core/types.js';
import { Check, Copy, Eye, FileText, FlaskConical, Pencil, QrCode, Server, Share2, Trash2, Users } from '@lucide/vue';
import { getItemTags } from '@/utils/tags.js';
import { useI18n } from '@/i18n/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { openContextMenu } from '@/composables/useContextMenu.js';

const { t } = useI18n();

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
  'open-copy': [];
  'manage-shares': [];
  preview: [];
  simulate: [];
  'view-logs': [];
  qrcode: [];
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
const isPublic = computed(() => props.profile?.isPublic === true);
const shareCount = computed(() => Math.max(0, Number(props.profile?.shareCount || 0)));
const memberCount = computed(() => Math.max(0, Number(props.profile?.memberCount || 0)));
const selfHostedEnabled = computed(() => Boolean(props.profile?.selfHostedSource?.enabled));
const selfHostedNodeCount = computed(() =>
  selfHostedEnabled.value ? Math.max(0, Number(props.profile?.selfHostedNodeCount || 0)) : 0,
);
const shareActionLabel = computed(() =>
  shareCount.value > 0 ? `${t('profileShares.manageAction')} (${shareCount.value})` : t('profileShares.manageAction'),
);

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode || props.isSorting) return;
  openContextMenu(event, [
    {
      label: t('profiles.copySubscription'),
      icon: Copy,
      action: () => emit('open-copy'),
    },
    {
      label: shareActionLabel.value,
      icon: Share2,
      action: () => emit('manage-shares'),
    },
    { type: 'separator' },
    {
      label: t('actions.previewNodes'),
      icon: Eye,
      action: () => emit('preview'),
    },
    {
      label: t('actions.showQrCode'),
      icon: QrCode,
      action: () => emit('qrcode'),
    },
    {
      label: t('actions.viewLogs'),
      icon: FileText,
      action: () => emit('view-logs'),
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
      <div class="bezel-card-inner flex flex-1 flex-col p-3.5">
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
              :aria-label="t('profileShares.manageAction')"
              :title="shareActionLabel"
              class="relative flex h-7 items-center justify-center gap-1 rounded-md border border-transparent px-1.5 hover:border-line-strong hover:bg-hover text-fg-muted hover:text-fg transition-colors"
              data-testid="profile-card-shares-btn"
              type="button"
              @click.stop="emit('manage-shares')"
            >
              <Share2 class="w-4 h-4" />
              <span
                v-if="shareCount > 0"
                class="text-[10px] font-mono leading-none text-fg-muted"
                data-testid="profile-card-share-count"
              >
                {{ shareCount }}
              </span>
            </button>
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
              :teleport-to-body="true"
              menu-width-class="w-40"
              trigger-class="h-7 w-7 border-transparent"
            >
              <template #menu="{ close }">
                <button
                  class="more-menu-item"
                  data-testid="profile-menu-preview"
                  type="button"
                  @click="
                    emit('preview');
                    close();
                  "
                >
                  <Eye />
                  <span>{{ t('actions.previewNodes') }}</span>
                </button>
                <button
                  class="more-menu-item"
                  data-testid="profile-menu-simulate"
                  type="button"
                  @click="
                    emit('simulate');
                    close();
                  "
                >
                  <FlaskConical />
                  <span>{{ t('actions.simulateClient') }}</span>
                </button>
                <button
                  class="more-menu-item"
                  data-testid="profile-menu-qrcode"
                  type="button"
                  @click="
                    emit('qrcode');
                    close();
                  "
                >
                  <QrCode stroke-width="1.5" />
                  <span>{{ t('actions.showQrCode') }}</span>
                </button>
                <div class="more-menu-separator"></div>
                <button
                  class="more-menu-item more-menu-item-destructive"
                  data-testid="profile-menu-delete"
                  type="button"
                  @click="
                    emit('delete');
                    close();
                  "
                >
                  <Trash2 />
                  <span>{{ t('actions.delete') }}</span>
                </button>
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
          <span
            v-else-if="isPublic"
            class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-sm border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
            {{ t('profiles.public') }}
          </span>
          <span
            v-else
            class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-sm border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-fg-subtle shrink-0"></span>
            {{ t('profiles.private') }}
          </span>

          <button
            v-if="memberCount > 0"
            class="inline-flex h-5 items-center gap-1 shrink-0 rounded-md border border-indigo-500/35 bg-indigo-500/10 px-2 text-xs font-medium leading-none text-indigo-600 dark:text-indigo-400 hover:bg-indigo-500/15 transition-colors cursor-pointer"
            data-testid="profile-member-count-badge"
            title="点击管理该订阅组的关联用户"
            type="button"
            @click.stop="emit('manage-shares')"
          >
            <Users class="h-3 w-3 shrink-0" />
            <span>用户 {{ memberCount }}</span>
          </button>

          <div v-if="profileTags.length > 0" class="flex flex-wrap items-center gap-1.5" data-testid="profile-card-tags">
            <button
              v-for="tag in visibleTags"
              :key="tag"
              :title="tag"
              class="inline-flex h-5 max-w-27.5 shrink-0 items-center rounded-md border border-line bg-transparent px-2 text-xs font-medium leading-none text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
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

        <div class="bezel-well mt-2.5 mb-2.5 flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
          <div class="flex min-w-0 flex-wrap items-center gap-1.5">
            <span
              v-if="selfHostedEnabled"
              class="inline-flex h-5 items-center gap-1 rounded-sm border border-sky-500/30 bg-sky-500/10 px-1.5 text-xs font-mono leading-none text-sky-600 dark:text-sky-400"
              data-testid="profile-self-hosted-badge"
            >
              <Server class="h-3 w-3 shrink-0" />
              <span>自建 {{ selfHostedNodeCount }}</span>
            </span>
            <span class="font-mono text-fg">
              {{
                t('profiles.counts', {
                  subscriptions: subscriptionCount,
                  nodes: manualNodeCount,
                })
              }}
            </span>
            <span
              v-if="subProfileCount > 0"
              class="inline-flex h-5 items-center rounded-sm border border-line bg-transparent px-1.5 text-xs font-mono leading-none text-fg-muted"
            >
              {{ t('profileModal.subProfilesCountBadge', { count: subProfileCount }) }}
            </span>
          </div>
          <span class="shrink-0 font-mono text-fg-muted">
            {{ t('profiles.downloadCount', { count: profile.downloadCount || 0 }) }}
          </span>
        </div>

        <div
          :class="{ 'pointer-events-none': isSelectionMode }"
          class="grid grid-cols-2 gap-2 mt-auto"
          data-testid="profile-card-switches"
        >
          <label
            class="setting-switch-card min-w-0 cursor-pointer select-none gap-2 px-3 transition-colors hover:border-line-strong"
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
          <label
            class="setting-switch-card min-w-0 cursor-pointer select-none gap-2 px-3 transition-colors hover:border-line-strong"
          >
            <span class="truncate text-xs font-medium text-fg-muted">{{ t('profiles.publicAccess') }}</span>
            <Switch
              :aria-label="t('profiles.publicAccess')"
              :model-value="isPublic"
              class="shrink-0"
              data-testid="profile-public-switch"
              @update:model-value="(val) => emit('change', { ...profile, isPublic: Boolean(val) })"
            />
          </label>
        </div>
      </div>

      <div :class="{ 'pointer-events-none': isSelectionMode }" class="bezel-card-tray flex-wrap">
        <div class="flex items-center gap-2 sm:gap-4">
          <button
            class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-card-inner px-3 py-1 text-xs font-medium text-fg transition-colors hover:bg-hover"
            @click="emit('open-copy')"
          >
            <Copy class="h-3.5 w-3.5 shrink-0" />
            {{ t('profiles.copySubscription') }}
          </button>
        </div>
        <div class="flex items-center gap-1.5 transition-opacity duration-200">
          <button
            :title="t('actions.viewLogs')"
            class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-card-inner px-2.5 py-1 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
            @click.stop="emit('view-logs')"
          >
            <FileText class="h-3.5 w-3.5 shrink-0" />
            {{ t('actions.viewLog') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
