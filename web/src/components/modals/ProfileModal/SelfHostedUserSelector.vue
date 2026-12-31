<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ArrowDown, ArrowRight, ArrowUp, Check, Users, X } from '@lucide/vue';
import type { UserSpec } from '@/core/agent-types.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    modelValue?: string[];
    users?: UserSpec[];
  }>(),
  {
    modelValue: () => [],
    users: () => [],
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string[]];
  'go-users': [];
}>();

const searchTerm = ref('');

const selectedIds = computed<string[]>(() => (Array.isArray(props.modelValue) ? props.modelValue : []));
const selectedSet = computed(() => new Set(selectedIds.value));

const userById = computed(() => {
  const map = new Map<string, UserSpec>();
  for (const user of props.users) {
    map.set(user.id, user);
  }
  return map;
});

const filteredUsers = computed(() => {
  const q = searchTerm.value.trim().toLowerCase();
  if (!q) return props.users;
  return props.users.filter((user) => {
    const hay = `${user.email} ${user.note || ''} ${(user.tags || []).join(' ')} ${user.id}`.toLowerCase();
    return hay.includes(q);
  });
});

const selectedEntries = computed(() =>
  selectedIds.value.map((id) => ({
    id,
    user: userById.value.get(id) || null,
  })),
);

function isExpired(user: UserSpec): boolean {
  return Boolean(user.expiryTime && user.expiryTime > 0 && user.expiryTime < Date.now());
}

function toggleUser(id: string) {
  if (selectedSet.value.has(id)) {
    emit(
      'update:modelValue',
      selectedIds.value.filter((item) => item !== id),
    );
  } else {
    emit('update:modelValue', [...selectedIds.value, id]);
  }
}

function selectAllFiltered() {
  const next = [...selectedIds.value];
  const seen = new Set(next);
  for (const user of filteredUsers.value) {
    if (!seen.has(user.id)) {
      seen.add(user.id);
      next.push(user.id);
    }
  }
  emit('update:modelValue', next);
}

function deselectAllFiltered() {
  const filteredSet = new Set(filteredUsers.value.map((user) => user.id));
  emit(
    'update:modelValue',
    selectedIds.value.filter((id) => !filteredSet.has(id)),
  );
}

function removeSelected(id: string) {
  emit(
    'update:modelValue',
    selectedIds.value.filter((item) => item !== id),
  );
}

function moveSelected(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= selectedIds.value.length) return;
  const next = [...selectedIds.value];
  const [moved] = next.splice(index, 1);
  next.splice(target, 0, moved);
  emit('update:modelValue', next);
}
</script>

<template>
  <div class="space-y-3 text-xs" data-testid="self-hosted-user-selector">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <p class="text-[11px] text-fg-muted">
        {{ t('profileModal.selfHostedUsersHint') }}
      </p>
      <Button
        data-testid="self-hosted-go-users-btn"
        size="xs"
        type="button"
        variant="secondary"
        @click="emit('go-users')"
      >
        <span>{{ t('profileModal.goManageSelfHostedUsers') }}</span>
        <ArrowRight class="h-3 w-3 shrink-0" />
      </Button>
    </div>

    <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <!-- Available Users -->
      <div class="flex flex-col rounded-md border border-line bg-surface/60">
        <div class="flex flex-wrap items-center gap-2 border-b border-line-subtle p-2.5">
          <SearchInput
            v-model="searchTerm"
            :clear-label="t('actions.clearSearch')"
            :placeholder="t('profileModal.selfHostedUsersSearchPlaceholder')"
            class="min-w-36 flex-1"
            size="sm"
          />
          <div class="flex items-center gap-1 shrink-0">
            <Button
              :disabled="filteredUsers.length === 0"
              data-testid="self-hosted-users-select-all"
              size="xs"
              type="button"
              variant="ghost"
              @click="selectAllFiltered"
            >
              {{ t('profileModal.selectAll') }}
            </Button>
            <Button
              :disabled="selectedIds.length === 0"
              data-testid="self-hosted-users-clear"
              size="xs"
              type="button"
              variant="ghost"
              @click="deselectAllFiltered"
            >
              {{ t('profileModal.deselectAll') }}
            </Button>
          </div>
        </div>

        <div class="max-h-60 divide-y divide-line-subtle overflow-y-auto">
          <div v-if="filteredUsers.length === 0" class="px-3 py-6 text-center text-[11px] text-fg-subtle">
            {{ t('profileModal.selfHostedUsersNoMatch') }}
          </div>
          <button
            v-for="user in filteredUsers"
            :key="user.id"
            :class="selectedSet.has(user.id) ? 'bg-accent/5' : 'hover:bg-hover/40'"
            :data-user-id="user.id"
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left transition-colors cursor-pointer"
            data-testid="self-hosted-user-option"
            type="button"
            @click="toggleUser(user.id)"
          >
            <div class="flex min-w-0 flex-1 items-center gap-2">
              <span
                :class="
                  selectedSet.has(user.id)
                    ? 'border-accent bg-accent text-accent-fg'
                    : 'border-line-strong bg-transparent'
                "
                class="flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border transition-colors"
              >
                <Check v-if="selectedSet.has(user.id)" class="h-3 w-3" stroke-width="3" />
              </span>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="truncate font-medium text-fg">{{ user.email }}</span>
                  <Badge v-if="!user.enable" class="shrink-0" size="2xs" variant="muted">
                    {{ t('profileModal.selfHostedUserDisabled') }}
                  </Badge>
                  <Badge v-else-if="user.quotaDisabled" class="shrink-0" size="2xs" variant="danger">
                    {{ t('profileModal.selfHostedUserQuotaExceeded') }}
                  </Badge>
                  <Badge v-else-if="isExpired(user)" class="shrink-0" size="2xs" variant="warning">
                    {{ t('profileModal.selfHostedUserExpired') }}
                  </Badge>
                </div>
                <div v-if="user.note || (user.tags && user.tags.length > 0)" class="mt-0.5 flex items-center gap-1.5">
                  <span v-if="user.note" class="truncate text-[11px] text-fg-subtle">{{ user.note }}</span>
                  <span
                    v-for="tag in (user.tags || []).slice(0, 2)"
                    :key="tag"
                    class="inline-flex h-4 shrink-0 items-center rounded-sm border border-line px-1 text-[10px] text-fg-muted"
                  >
                    {{ tag }}
                  </span>
                </div>
              </div>
            </div>
            <Badge class="shrink-0 font-mono" size="xs" variant="default">
              {{ t('profileModal.selfHostedUserNodes', { count: user.nodeCount || 0 }) }}
            </Badge>
          </button>
        </div>
      </div>

      <!-- Selected Ordered List -->
      <div class="flex flex-col rounded-md border border-line bg-surface/60" data-testid="self-hosted-selected-users">
        <div class="flex items-center justify-between gap-2 border-b border-line-subtle px-3 py-2.5">
          <span class="inline-flex items-center gap-1.5 font-medium text-fg">
            <Users class="h-3.5 w-3.5 text-fg-muted" />
            <span>{{ t('profileModal.selfHostedSelectedTitle', { count: selectedEntries.length }) }}</span>
          </span>
          <span class="text-[11px] text-fg-subtle">{{ t('profileModal.selfHostedOrderHint') }}</span>
        </div>

        <div class="max-h-60 divide-y divide-line-subtle overflow-y-auto">
          <div v-if="selectedEntries.length === 0" class="px-3 py-6 text-center text-[11px] text-fg-subtle">
            {{ t('profileModal.selfHostedSelectedEmpty') }}
          </div>
          <div
            v-for="(entry, idx) in selectedEntries"
            :key="entry.id"
            class="flex items-center justify-between gap-2 px-3 py-2"
            data-testid="self-hosted-selected-row"
          >
            <div class="flex min-w-0 flex-1 items-center gap-2">
              <span class="w-4 shrink-0 font-mono text-[11px] text-fg-subtle">{{ idx + 1 }}</span>
              <span class="truncate font-medium text-fg">
                {{ entry.user?.email || entry.id }}
              </span>
              <Badge v-if="entry.user" class="shrink-0 font-mono" size="2xs" variant="muted">
                {{ t('profileModal.selfHostedUserNodes', { count: entry.user.nodeCount || 0 }) }}
              </Badge>
              <Badge v-else class="shrink-0" size="2xs" variant="warning">
                {{ t('profileModal.selfHostedUserMissing') }}
              </Badge>
            </div>
            <div class="flex items-center gap-0.5 shrink-0">
              <button
                :aria-label="t('actions.moveUp')"
                :disabled="idx === 0"
                class="inline-flex h-6 w-6 items-center justify-center rounded-sm text-fg-muted hover:bg-hover hover:text-fg disabled:opacity-35 cursor-pointer"
                data-testid="self-hosted-move-up"
                type="button"
                @click="moveSelected(idx, -1)"
              >
                <ArrowUp class="h-3 w-3" />
              </button>
              <button
                :aria-label="t('actions.moveDown')"
                :disabled="idx === selectedEntries.length - 1"
                class="inline-flex h-6 w-6 items-center justify-center rounded-sm text-fg-muted hover:bg-hover hover:text-fg disabled:opacity-35 cursor-pointer"
                data-testid="self-hosted-move-down"
                type="button"
                @click="moveSelected(idx, 1)"
              >
                <ArrowDown class="h-3 w-3" />
              </button>
              <button
                :aria-label="t('actions.remove')"
                class="inline-flex h-6 w-6 items-center justify-center rounded-sm text-fg-muted hover:bg-hover hover:text-status-danger cursor-pointer"
                data-testid="self-hosted-remove-selected"
                type="button"
                @click="removeSelected(entry.id)"
              >
                <X class="h-3 w-3" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
