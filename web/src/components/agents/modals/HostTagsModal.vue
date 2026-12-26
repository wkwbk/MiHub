<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ArrowDown, ArrowUp, Check, Loader2, Pencil, Plus, Tag, Trash2, Wifi, WifiOff, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentWorkerTags } from '@/lib/agent-api.js';
import { getItemTags, normalizeTagName } from '@/utils/tags.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogSection,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import type { WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  tags: string[];
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [payload: { tags: string[]; workers: WorkerInfo[] }];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const draftTags = ref<string[]>([]);
const draftAssignments = ref<Record<string, string[]>>({});
const newTagName = ref('');
const editingIndex = ref<number | null>(null);
const editingName = ref('');
const saving = ref(false);
const localError = ref('');

function initDraftFromProps() {
  const seenLower = new Map<string, string>();
  const initialTags: string[] = [];

  for (const raw of props.tags || []) {
    const clean = normalizeTagName(raw);
    if (!clean) continue;
    const key = clean.toLowerCase();
    if (seenLower.has(key)) continue;
    seenLower.set(key, clean);
    initialTags.push(clean);
  }

  const extra: string[] = [];
  for (const wk of props.workers) {
    for (const rawTag of getItemTags(wk)) {
      const key = rawTag.toLowerCase();
      if (seenLower.has(key)) continue;
      seenLower.set(key, rawTag);
      extra.push(rawTag);
    }
  }
  if (extra.length > 0) {
    extra.sort((a, b) => a.localeCompare(b));
    initialTags.push(...extra);
  }

  const assignments: Record<string, string[]> = {};
  for (const wk of props.workers) {
    const workerTagKeys = new Set(getItemTags(wk).map((tag) => tag.toLowerCase()));
    assignments[wk.id] = initialTags.filter((tag) => workerTagKeys.has(tag.toLowerCase()));
  }

  draftTags.value = initialTags;
  draftAssignments.value = assignments;
  newTagName.value = '';
  editingIndex.value = null;
  editingName.value = '';
  localError.value = '';
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      initDraftFromProps();
    }
  },
  { immediate: true },
);

const sortedWorkers = computed(() => [...props.workers].sort((a, b) => a.name.localeCompare(b.name)));

const tagHostCounts = computed(() => {
  const counts = new Map<string, number>();
  for (const tag of draftTags.value) {
    counts.set(tag, 0);
  }
  for (const wk of props.workers) {
    const assigned = new Set((draftAssignments.value[wk.id] || []).map((tag) => tag.toLowerCase()));
    for (const tag of draftTags.value) {
      if (assigned.has(tag.toLowerCase())) {
        counts.set(tag, (counts.get(tag) || 0) + 1);
      }
    }
  }
  return counts;
});

function handleAddTag() {
  const name = normalizeTagName(newTagName.value);
  if (!name) return;
  const lower = name.toLowerCase();
  if (draftTags.value.some((existing) => existing.toLowerCase() === lower)) {
    localError.value = t('agents.hostTagsModal.duplicateTag', { name });
    return;
  }
  localError.value = '';
  draftTags.value = [...draftTags.value, name];
  newTagName.value = '';
}

function startRename(index: number) {
  editingIndex.value = index;
  editingName.value = draftTags.value[index] || '';
  localError.value = '';
}

function cancelRename() {
  editingIndex.value = null;
  editingName.value = '';
  localError.value = '';
}

function commitRename(index: number) {
  const oldName = draftTags.value[index];
  const nextName = normalizeTagName(editingName.value);
  if (!oldName || !nextName) {
    cancelRename();
    return;
  }
  const nextLower = nextName.toLowerCase();
  const conflict = draftTags.value.some((existing, idx) => idx !== index && existing.toLowerCase() === nextLower);
  if (conflict) {
    localError.value = t('agents.hostTagsModal.duplicateTag', { name: nextName });
    return;
  }
  localError.value = '';
  if (nextName !== oldName) {
    const updatedTags = [...draftTags.value];
    updatedTags[index] = nextName;
    draftTags.value = updatedTags;

    const nextAssignments: Record<string, string[]> = {};
    for (const [wid, list] of Object.entries(draftAssignments.value)) {
      const seen = new Set<string>();
      const mapped: string[] = [];
      for (const item of list) {
        const replaced = item.toLowerCase() === oldName.toLowerCase() ? nextName : item;
        const key = replaced.toLowerCase();
        if (seen.has(key)) continue;
        seen.add(key);
        mapped.push(replaced);
      }
      nextAssignments[wid] = mapped;
    }
    draftAssignments.value = nextAssignments;
  }
  editingIndex.value = null;
  editingName.value = '';
}

function moveTag(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= draftTags.value.length) return;
  const updated = [...draftTags.value];
  const [item] = updated.splice(index, 1);
  updated.splice(target, 0, item);
  draftTags.value = updated;
  if (editingIndex.value === index) {
    editingIndex.value = target;
  } else if (editingIndex.value === target) {
    editingIndex.value = index;
  }
}

function removeTag(index: number) {
  const removed = draftTags.value[index];
  if (!removed) return;
  const removedLower = removed.toLowerCase();
  draftTags.value = draftTags.value.filter((_, idx) => idx !== index);
  const nextAssignments: Record<string, string[]> = {};
  for (const [wid, list] of Object.entries(draftAssignments.value)) {
    nextAssignments[wid] = list.filter((tag) => tag.toLowerCase() !== removedLower);
  }
  draftAssignments.value = nextAssignments;
  if (editingIndex.value === index) {
    cancelRename();
  } else if (editingIndex.value !== null && editingIndex.value > index) {
    editingIndex.value -= 1;
  }
}

function hasWorkerTag(workerId: string, tagName: string): boolean {
  const list = draftAssignments.value[workerId] || [];
  const targetLower = tagName.toLowerCase();
  return list.some((tag) => tag.toLowerCase() === targetLower);
}

function toggleWorkerTag(workerId: string, tagName: string) {
  const current = draftAssignments.value[workerId] || [];
  const targetLower = tagName.toLowerCase();
  const exists = current.some((tag) => tag.toLowerCase() === targetLower);
  const selectedLower = new Set(
    exists
      ? current.filter((tag) => tag.toLowerCase() !== targetLower).map((tag) => tag.toLowerCase())
      : [...current.map((tag) => tag.toLowerCase()), targetLower],
  );
  draftAssignments.value = {
    ...draftAssignments.value,
    [workerId]: draftTags.value.filter((tag) => selectedLower.has(tag.toLowerCase())),
  };
}

async function handleSave() {
  if (editingIndex.value !== null) {
    commitRename(editingIndex.value);
    if (localError.value) return;
  }
  saving.value = true;
  localError.value = '';
  try {
    const seen = new Set<string>();
    const cleanTags: string[] = [];
    for (const raw of draftTags.value) {
      const clean = normalizeTagName(raw);
      if (!clean) continue;
      const key = clean.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      cleanTags.push(clean);
    }
    const cleanAssignments: Record<string, string[]> = {};
    for (const wk of props.workers) {
      const selectedLower = new Set((draftAssignments.value[wk.id] || []).map((tag) => tag.toLowerCase()));
      cleanAssignments[wk.id] = cleanTags.filter((tag) => selectedLower.has(tag.toLowerCase()));
    }
    const res = await saveAgentWorkerTags<{
      success: boolean;
      tags?: string[];
      workers?: WorkerInfo[];
      error?: string;
    }>({
      tags: cleanTags,
      assignments: cleanAssignments,
    });
    if (!res?.success) {
      const msg = res?.error || t('agents.hostTagsModal.saveFailed');
      localError.value = msg;
      emit('flash', msg, true);
      return;
    }
    emit('saved', {
      tags: Array.isArray(res.tags) ? res.tags : cleanTags,
      workers: Array.isArray(res.workers) ? res.workers : props.workers,
    });
    emit('flash', t('agents.hostTagsModal.savedToast'));
    emit('update:show', false);
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    localError.value = msg;
    emit('flash', msg, true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent size="lg">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <Tag class="h-4 w-4 text-fg shrink-0" />
              <DialogTitle class="truncate">{{ t('agents.hostTagsModal.title') }}</DialogTitle>
            </div>
            <DialogDescription>{{ t('agents.hostTagsModal.description') }}</DialogDescription>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div class="bezel-sections">
          <div class="space-y-4">
            <!-- Add New Tag -->
            <form class="flex items-center gap-2" @submit.prevent="handleAddTag">
              <input
                v-model="newTagName"
                :placeholder="t('agents.hostTagsModal.newTagPlaceholder')"
                class="flex-1 min-w-0 h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                data-testid="host-tags-new-input"
                type="text"
              />
              <Button
                :disabled="!newTagName.trim() || saving"
                data-testid="host-tags-add-btn"
                size="sm"
                type="submit"
                variant="secondary"
              >
                <Plus class="h-3.5 w-3.5 shrink-0" />
                <span>{{ t('agents.hostTagsModal.addTag') }}</span>
              </Button>
            </form>

            <div v-if="localError" class="callout-danger" data-testid="host-tags-error">
              {{ localError }}
            </div>

            <!-- Tag List (Order / Rename / Delete) -->
            <div class="space-y-2">
              <div
                v-if="draftTags.length === 0"
                class="py-5 text-center text-xs text-fg-muted"
                data-testid="host-tags-empty"
              >
                {{ t('agents.hostTagsModal.emptyTags') }}
              </div>
              <div
                v-else
                class="rounded-md border border-line bg-surface divide-y divide-line-subtle overflow-hidden"
                data-testid="host-tags-list"
              >
                <div
                  v-for="(tagName, idx) in draftTags"
                  :key="`${idx}-${tagName}`"
                  class="flex items-center justify-between gap-2 px-3 py-2 text-xs"
                  data-testid="host-tags-row"
                >
                  <div v-if="editingIndex === idx" class="flex items-center gap-1.5 flex-1 min-w-0">
                    <input
                      v-model="editingName"
                      class="flex-1 min-w-0 h-7 px-2 rounded-md border border-line-strong bg-inset text-xs text-fg focus:outline-none"
                      data-testid="host-tags-rename-input"
                      type="text"
                      @keydown.enter.prevent="commitRename(idx)"
                      @keydown.esc.prevent="cancelRename"
                    />
                    <button
                      :aria-label="t('agents.hostTagsModal.confirmRename')"
                      :title="t('agents.hostTagsModal.confirmRename')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line bg-active text-fg hover:bg-hover transition-colors cursor-pointer"
                      data-testid="host-tags-rename-confirm"
                      type="button"
                      @click="commitRename(idx)"
                    >
                      <Check class="h-3.5 w-3.5" />
                    </button>
                    <button
                      :aria-label="t('agents.hostTagsModal.cancelRename')"
                      :title="t('agents.hostTagsModal.cancelRename')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-line text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
                      type="button"
                      @click="cancelRename"
                    >
                      <X class="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <template v-else>
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="font-medium text-fg truncate">{{ tagName }}</span>
                      <Badge size="xs" variant="muted">
                        {{ t('agents.hostTagsModal.hostCount', { count: tagHostCounts.get(tagName) || 0 }) }}
                      </Badge>
                    </div>
                    <div class="flex items-center gap-1 shrink-0">
                      <button
                        :aria-label="t('agents.hostTagsModal.moveUp')"
                        :disabled="idx === 0 || saving"
                        :title="t('agents.hostTagsModal.moveUp')"
                        class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 disabled:cursor-not-allowed transition-colors cursor-pointer"
                        data-testid="host-tags-move-up"
                        type="button"
                        @click="moveTag(idx, -1)"
                      >
                        <ArrowUp class="h-3.5 w-3.5" />
                      </button>
                      <button
                        :aria-label="t('agents.hostTagsModal.moveDown')"
                        :disabled="idx === draftTags.length - 1 || saving"
                        :title="t('agents.hostTagsModal.moveDown')"
                        class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 disabled:cursor-not-allowed transition-colors cursor-pointer"
                        data-testid="host-tags-move-down"
                        type="button"
                        @click="moveTag(idx, 1)"
                      >
                        <ArrowDown class="h-3.5 w-3.5" />
                      </button>
                      <button
                        :aria-label="t('agents.hostTagsModal.rename')"
                        :disabled="saving"
                        :title="t('agents.hostTagsModal.rename')"
                        class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 transition-colors cursor-pointer"
                        data-testid="host-tags-rename-btn"
                        type="button"
                        @click="startRename(idx)"
                      >
                        <Pencil class="h-3.5 w-3.5" />
                      </button>
                      <button
                        :aria-label="t('agents.hostTagsModal.deleteTag')"
                        :disabled="saving"
                        :title="t('agents.hostTagsModal.deleteTag')"
                        class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger disabled:opacity-35 transition-colors cursor-pointer"
                        data-testid="host-tags-delete-btn"
                        type="button"
                        @click="removeTag(idx)"
                      >
                        <Trash2 class="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </template>
                </div>
              </div>
            </div>
          </div>

          <!-- Host Multi-Tag Assignments -->
          <DialogSection :title="t('agents.hostTagsModal.hostAssignments')" flush>
            <div v-if="sortedWorkers.length === 0" class="py-4 text-center text-xs text-fg-muted">
              {{ t('agents.hostTagsModal.noHosts') }}
            </div>
            <div v-else class="divide-y divide-line-subtle" data-testid="host-tags-assignments">
              <div
                v-for="wk in sortedWorkers"
                :key="wk.id"
                class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2 px-3.5 py-2.5 sm:px-4 text-xs"
              >
                <div class="flex items-center gap-2 min-w-0 shrink-0">
                  <Wifi
                    v-if="wk.online"
                    :title="t('agents.telemetry.online')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                    data-testid="host-status-online-icon"
                  />
                  <WifiOff
                    v-else
                    :title="t('agents.telemetry.offline')"
                    aria-hidden="true"
                    class="h-3.5 w-3.5 text-fg-muted shrink-0"
                    data-testid="host-status-offline-icon"
                  />
                  <CountryFlag :code="wk.region" />
                  <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="font-medium truncate">{{
                    wk.name
                  }}</span>
                </div>
                <div v-if="draftTags.length === 0" class="text-[11px] text-fg-subtle">
                  {{ t('agents.hostTagsModal.noTagsToAssign') }}
                </div>
                <div v-else class="flex flex-wrap items-center gap-1.5 sm:justify-end">
                  <FilterChip
                    v-for="tagName in draftTags"
                    :key="tagName"
                    :active="hasWorkerTag(wk.id, tagName)"
                    :data-testid="`host-tag-assign-${wk.id}-${tagName}`"
                    :disabled="saving"
                    size="sm"
                    variant="subtle"
                    @click="toggleWorkerTag(wk.id, tagName)"
                  >
                    <Check v-if="hasWorkerTag(wk.id, tagName)" class="h-3 w-3 shrink-0" />
                    <span>{{ tagName }}</span>
                  </FilterChip>
                </div>
              </div>
            </div>
          </DialogSection>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button :disabled="saving" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.hostTagsModal.cancel') }}
        </Button>
        <Button :disabled="saving" data-testid="host-tags-save-btn" type="button" @click="handleSave">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? t('agents.hostTagsModal.saving') : t('agents.hostTagsModal.save') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
