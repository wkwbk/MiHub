<script setup lang="ts">
import { computed } from 'vue';
import type { ProfileConfig } from '@/core/types.js';
import { Check, Copy, Eye, FileText, Pencil, QrCode, Share2, Trash2 } from '@lucide/vue';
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
  }>(),
  {
    isSorting: false,
    isSelectionMode: false,
    isSelected: false,
  },
);

const emit = defineEmits<{
  delete: [];
  change: [profile: ProfileConfig];
  edit: [];
  'open-copy': [];
  'manage-shares': [];
  preview: [];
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

function handleCardContextMenu(event: MouseEvent): void {
  if (props.isSelectionMode || props.isSorting) return;
  openContextMenu(event, [
    {
      label: t('profiles.copySubscription'),
      icon: Copy,
      action: () => emit('open-copy'),
    },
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
    :class="[
      isSelectionMode && isSelected ? 'border-line-strong bg-active' : 'border-line bg-surface',
      {
        'opacity-60': !isEnabled && !isSelectionMode,
        'cursor-pointer': isSelectionMode,
      },
    ]"
    class="group flex h-full flex-col rounded-md border card-shadow p-3.5 hover:-translate-y-0.5 hover:z-10 transition-all duration-200"
    @click="isSelectionMode ? emit('toggle-select') : null"
    @contextmenu="handleCardContextMenu"
  >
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
          :title="t('profileShares.manageAction')"
          class="relative flex h-7 items-center justify-center gap-1 rounded-md border border-transparent px-1.5 hover:border-line-strong hover:bg-hover text-fg-muted hover:text-fg transition-colors"
          data-testid="profile-card-shares-btn"
          type="button"
          @click.stop="emit('manage-shares')"
        >
          <Share2 class="w-4 h-4" />
          <span
            v-if="(profile.shareCount || 0) > 0"
            class="text-[10px] font-mono leading-none text-fg-muted"
            data-testid="profile-card-share-count"
          >
            {{ profile.shareCount }}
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
              data-testid="profile-menu-shares"
              type="button"
              @click="
                emit('manage-shares');
                close();
              "
            >
              <Share2 />
              <span>{{ t('profileShares.manageAction') }}</span>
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
        class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
      >
        <span class="h-1.5 w-1.5 rounded-full bg-zinc-500 shrink-0"></span>
        {{ t('profiles.disabled') }}
      </span>
      <span
        v-else-if="isPublic"
        class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
      >
        <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
        {{ t('profiles.public') }}
      </span>
      <span
        v-else
        class="inline-flex h-5 items-center gap-1.5 shrink-0 rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-muted"
      >
        <span class="h-1.5 w-1.5 rounded-full bg-zinc-500 shrink-0"></span>
        {{ t('profiles.private') }}
      </span>

      <div
        v-if="profileTags.length > 0"
        class="flex flex-wrap items-center gap-1.5"
        data-testid="profile-card-tags"
      >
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
          class="inline-flex h-5 shrink-0 items-center rounded-md border border-line bg-transparent px-2 text-xs font-mono leading-none text-fg-subtle"
        >
          +{{ overflowCount }}
        </span>
      </div>
    </div>

    <div
      class="mt-2.5 mb-2.5 flex flex-wrap items-center justify-between gap-2 rounded-md border border-line/70 bg-transparent px-3 py-2 text-xs"
    >
      <div class="flex min-w-0 flex-wrap items-center gap-1.5">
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
          class="inline-flex h-5 items-center rounded-md border border-line bg-transparent px-1.5 text-xs font-mono leading-none text-fg-muted"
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
      class="mb-2.5 grid gap-2 rounded-md border border-line bg-transparent px-3 py-2.5 text-xs"
    >
      <div class="flex items-center justify-between gap-3 text-fg-muted">
        <span class="shrink-0">{{ t('profiles.enabledStatus') }}</span>
        <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
          <Switch
            :model-value="isEnabled"
            @update:model-value="(val) => $emit('change', { ...profile, enabled: val })"
          />
          <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{ t('profiles.enable') }}</span>
        </label>
      </div>
      <div class="flex items-center justify-between gap-3 text-fg-muted">
        <span class="shrink-0">{{ t('profiles.publicAccess') }}</span>
        <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
          <Switch
            :model-value="isPublic"
            @update:model-value="(val) => $emit('change', { ...profile, isPublic: val })"
          />
          <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{ t('profiles.publicSwitch') }}</span>
        </label>
      </div>
    </div>

    <div
      :class="{ 'pointer-events-none': isSelectionMode }"
      class="mt-auto flex flex-wrap items-center justify-between gap-3 border-t border-line pt-2.5"
    >
      <div class="flex items-center gap-2 sm:gap-4">
        <button
          class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-elevated-card px-3 py-1.5 text-xs font-medium text-fg transition-colors hover:bg-hover"
          @click="emit('open-copy')"
        >
          <Copy class="h-3.5 w-3.5 shrink-0" />
          {{ t('profiles.copySubscription') }}
        </button>
      </div>
      <div class="flex items-center gap-1.5 transition-opacity duration-200">
        <button
          :title="t('actions.viewLogs')"
          class="inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent px-3 py-1.5 text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg"
          @click.stop="emit('view-logs')"
        >
          <FileText class="h-3.5 w-3.5 shrink-0" />
          {{ t('actions.viewLog') }}
        </button>
      </div>
    </div>
  </div>
</template>
