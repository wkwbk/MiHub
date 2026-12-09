<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ArrowDown, ArrowUp, Check, Layers, Loader2, Pencil, Plus, Trash2, X } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentWorkerGroups } from '@/lib/agent-api.js';
import { Button } from '@/components/ui/button/index.js';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import type { WorkerInfo } from '../types.js';

const UNGROUPED_SENTINEL = '__ungrouped__';

const props = defineProps<{
  show: boolean;
  groups: string[];
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [payload: { groups: string[]; workers: WorkerInfo[] }];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const draftGroups = ref<string[]>([]);
const draftAssignments = ref<Record<string, string>>({});
const newGroupName = ref('');
const editingIndex = ref<number | null>(null);
const editingName = ref('');
const saving = ref(false);
const localError = ref('');

function initDraftFromProps() {
  const seen = new Set<string>();
  const initialGroups: string[] = [];
  for (const raw of props.groups || []) {
    const g = (raw || '').trim();
    if (!g || seen.has(g)) continue;
    seen.add(g);
    initialGroups.push(g);
  }
  const extra: string[] = [];
  const assignments: Record<string, string> = {};
  for (const wk of props.workers) {
    const g = (wk.group || '').trim();
    assignments[wk.id] = g;
    if (g && !seen.has(g)) {
      seen.add(g);
      extra.push(g);
    }
  }
  if (extra.length > 0) {
    extra.sort((a, b) => a.localeCompare(b));
    initialGroups.push(...extra);
  }
  draftGroups.value = initialGroups;
  draftAssignments.value = assignments;
  newGroupName.value = '';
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

const groupHostCounts = computed(() => {
  const counts = new Map<string, number>();
  for (const g of draftGroups.value) {
    counts.set(g, 0);
  }
  for (const wk of props.workers) {
    const assigned = (draftAssignments.value[wk.id] || '').trim();
    if (assigned && counts.has(assigned)) {
      counts.set(assigned, (counts.get(assigned) || 0) + 1);
    }
  }
  return counts;
});

function handleAddGroup() {
  const name = newGroupName.value.trim();
  if (!name) return;
  if (draftGroups.value.includes(name)) {
    localError.value = t('agents.hostGroupsModal.duplicateGroup', { name });
    return;
  }
  localError.value = '';
  draftGroups.value = [...draftGroups.value, name];
  newGroupName.value = '';
}

function startRename(index: number) {
  editingIndex.value = index;
  editingName.value = draftGroups.value[index] || '';
  localError.value = '';
}

function cancelRename() {
  editingIndex.value = null;
  editingName.value = '';
  localError.value = '';
}

function commitRename(index: number) {
  const oldName = draftGroups.value[index];
  const nextName = editingName.value.trim();
  if (!oldName || !nextName) {
    cancelRename();
    return;
  }
  if (nextName !== oldName && draftGroups.value.includes(nextName)) {
    localError.value = t('agents.hostGroupsModal.duplicateGroup', { name: nextName });
    return;
  }
  localError.value = '';
  if (nextName !== oldName) {
    const updatedGroups = [...draftGroups.value];
    updatedGroups[index] = nextName;
    draftGroups.value = updatedGroups;
    const nextAssignments: Record<string, string> = { ...draftAssignments.value };
    for (const [wid, assigned] of Object.entries(nextAssignments)) {
      if (assigned === oldName) {
        nextAssignments[wid] = nextName;
      }
    }
    draftAssignments.value = nextAssignments;
  }
  editingIndex.value = null;
  editingName.value = '';
}

function moveGroup(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= draftGroups.value.length) return;
  const updated = [...draftGroups.value];
  const [item] = updated.splice(index, 1);
  updated.splice(target, 0, item);
  draftGroups.value = updated;
  if (editingIndex.value === index) {
    editingIndex.value = target;
  } else if (editingIndex.value === target) {
    editingIndex.value = index;
  }
}

function removeGroup(index: number) {
  const removed = draftGroups.value[index];
  if (!removed) return;
  draftGroups.value = draftGroups.value.filter((_, idx) => idx !== index);
  const nextAssignments: Record<string, string> = { ...draftAssignments.value };
  for (const [wid, assigned] of Object.entries(nextAssignments)) {
    if (assigned === removed) {
      nextAssignments[wid] = '';
    }
  }
  draftAssignments.value = nextAssignments;
  if (editingIndex.value === index) {
    cancelRename();
  } else if (editingIndex.value !== null && editingIndex.value > index) {
    editingIndex.value -= 1;
  }
}

function setWorkerGroup(workerId: string, val: unknown) {
  const strVal = String(val ?? '');
  draftAssignments.value = {
    ...draftAssignments.value,
    [workerId]: strVal === UNGROUPED_SENTINEL ? '' : strVal,
  };
}

function getWorkerSelectValue(workerId: string): string {
  const g = (draftAssignments.value[workerId] || '').trim();
  return g && draftGroups.value.includes(g) ? g : UNGROUPED_SENTINEL;
}

async function handleSave() {
  if (editingIndex.value !== null) {
    commitRename(editingIndex.value);
    if (localError.value) return;
  }
  saving.value = true;
  localError.value = '';
  try {
    const cleanGroups = draftGroups.value.map((g) => g.trim()).filter(Boolean);
    const allowed = new Set(cleanGroups);
    const cleanAssignments: Record<string, string> = {};
    for (const wk of props.workers) {
      const assigned = (draftAssignments.value[wk.id] || '').trim();
      cleanAssignments[wk.id] = assigned && allowed.has(assigned) ? assigned : '';
    }
    const res = await saveAgentWorkerGroups<{
      success: boolean;
      groups?: string[];
      workers?: WorkerInfo[];
      error?: string;
    }>({
      groups: cleanGroups,
      assignments: cleanAssignments,
    });
    if (!res?.success) {
      const msg = res?.error || t('agents.hostGroupsModal.saveFailed');
      localError.value = msg;
      emit('flash', msg, true);
      return;
    }
    emit('saved', {
      groups: Array.isArray(res.groups) ? res.groups : cleanGroups,
      workers: Array.isArray(res.workers) ? res.workers : props.workers,
    });
    emit('flash', t('agents.hostGroupsModal.savedToast'));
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
        <div class="flex items-center gap-2">
          <Layers class="h-4 w-4 text-fg shrink-0" />
          <DialogTitle>{{ t('agents.hostGroupsModal.title') }}</DialogTitle>
        </div>
        <DialogDescription>{{ t('agents.hostGroupsModal.description') }}</DialogDescription>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5 space-y-5">
        <!-- Add New Group -->
        <form class="flex items-center gap-2" @submit.prevent="handleAddGroup">
          <input
            v-model="newGroupName"
            :placeholder="t('agents.hostGroupsModal.newGroupPlaceholder')"
            class="flex-1 min-w-0 h-8 px-2.5 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            data-testid="host-groups-new-input"
            type="text"
          />
          <Button
            :disabled="!newGroupName.trim() || saving"
            data-testid="host-groups-add-btn"
            size="sm"
            type="submit"
            variant="secondary"
          >
            <Plus class="h-3.5 w-3.5 shrink-0" />
            <span>{{ t('agents.hostGroupsModal.addGroup') }}</span>
          </Button>
        </form>

        <div
          v-if="localError"
          class="rounded-md border border-status-danger-border bg-status-danger-bg px-3 py-2 text-xs text-status-danger"
          data-testid="host-groups-error"
        >
          {{ localError }}
        </div>

        <!-- Group List (Order / Rename / Delete) -->
        <div class="space-y-2">
          <div
            v-if="draftGroups.length === 0"
            class="rounded-md border border-dashed border-line bg-inset/40 py-5 px-3 text-center text-xs text-fg-muted"
            data-testid="host-groups-empty"
          >
            {{ t('agents.hostGroupsModal.emptyGroups') }}
          </div>
          <div v-else class="space-y-1.5" data-testid="host-groups-list">
            <div
              v-for="(groupName, idx) in draftGroups"
              :key="`${idx}-${groupName}`"
              class="flex items-center justify-between gap-2 rounded-md border border-line bg-surface px-2.5 py-1.5 text-xs"
              data-testid="host-groups-row"
            >
              <div v-if="editingIndex === idx" class="flex items-center gap-1.5 flex-1 min-w-0">
                <input
                  v-model="editingName"
                  class="flex-1 min-w-0 h-7 px-2 rounded border border-line-strong bg-inset text-xs text-fg focus:outline-none"
                  data-testid="host-groups-rename-input"
                  type="text"
                  @keydown.enter.prevent="commitRename(idx)"
                  @keydown.esc.prevent="cancelRename"
                />
                <button
                  :aria-label="t('agents.hostGroupsModal.confirmRename')"
                  :title="t('agents.hostGroupsModal.confirmRename')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded border border-line bg-active text-fg hover:bg-hover transition-colors cursor-pointer"
                  data-testid="host-groups-rename-confirm"
                  type="button"
                  @click="commitRename(idx)"
                >
                  <Check class="h-3.5 w-3.5" />
                </button>
                <button
                  :aria-label="t('agents.hostGroupsModal.cancelRename')"
                  :title="t('agents.hostGroupsModal.cancelRename')"
                  class="inline-flex h-7 w-7 items-center justify-center rounded border border-line text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
                  type="button"
                  @click="cancelRename"
                >
                  <X class="h-3.5 w-3.5" />
                </button>
              </div>
              <template v-else>
                <div class="flex items-center gap-2 min-w-0">
                  <span class="font-medium text-fg truncate">{{ groupName }}</span>
                  <span
                    class="px-1.5 py-px rounded bg-inset border border-line text-[10px] font-mono text-fg-muted shrink-0"
                  >
                    {{ t('agents.hostGroupsModal.hostCount', { count: groupHostCounts.get(groupName) || 0 }) }}
                  </span>
                </div>
                <div class="flex items-center gap-1 shrink-0">
                  <button
                    :aria-label="t('agents.hostGroupsModal.moveUp')"
                    :disabled="idx === 0 || saving"
                    :title="t('agents.hostGroupsModal.moveUp')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 disabled:cursor-not-allowed transition-colors cursor-pointer"
                    data-testid="host-groups-move-up"
                    type="button"
                    @click="moveGroup(idx, -1)"
                  >
                    <ArrowUp class="h-3.5 w-3.5" />
                  </button>
                  <button
                    :aria-label="t('agents.hostGroupsModal.moveDown')"
                    :disabled="idx === draftGroups.length - 1 || saving"
                    :title="t('agents.hostGroupsModal.moveDown')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 disabled:cursor-not-allowed transition-colors cursor-pointer"
                    data-testid="host-groups-move-down"
                    type="button"
                    @click="moveGroup(idx, 1)"
                  >
                    <ArrowDown class="h-3.5 w-3.5" />
                  </button>
                  <button
                    :aria-label="t('agents.hostGroupsModal.rename')"
                    :disabled="saving"
                    :title="t('agents.hostGroupsModal.rename')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg disabled:opacity-35 transition-colors cursor-pointer"
                    data-testid="host-groups-rename-btn"
                    type="button"
                    @click="startRename(idx)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                  </button>
                  <button
                    :aria-label="t('agents.hostGroupsModal.deleteGroup')"
                    :disabled="saving"
                    :title="t('agents.hostGroupsModal.deleteGroup')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-transparent text-fg-muted hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger disabled:opacity-35 transition-colors cursor-pointer"
                    data-testid="host-groups-delete-btn"
                    type="button"
                    @click="removeGroup(idx)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </template>
            </div>
          </div>
        </div>

        <!-- Host Group Assignments -->
        <div class="space-y-2 border-t border-line pt-4">
          <h4 class="text-xs font-semibold text-fg">{{ t('agents.hostGroupsModal.hostAssignments') }}</h4>
          <div
            v-if="sortedWorkers.length === 0"
            class="rounded-md border border-dashed border-line bg-inset/40 py-4 px-3 text-center text-xs text-fg-muted"
          >
            {{ t('agents.hostGroupsModal.noHosts') }}
          </div>
          <div v-else class="space-y-1.5" data-testid="host-groups-assignments">
            <div
              v-for="wk in sortedWorkers"
              :key="wk.id"
              class="flex items-center justify-between gap-3 rounded-md border border-line bg-inset/40 px-2.5 py-1.5 text-xs"
            >
              <div class="flex items-center gap-2 min-w-0">
                <span :class="wk.online ? 'bg-emerald-500' : 'bg-fg-subtle'" class="h-2 w-2 rounded-full shrink-0" />
                <CountryFlag :code="wk.region" />
                <span class="font-medium text-fg truncate">{{ wk.name }}</span>
              </div>
              <div class="w-40 shrink-0">
                <Select
                  :disabled="saving"
                  :model-value="getWorkerSelectValue(wk.id)"
                  @update:model-value="(val) => setWorkerGroup(wk.id, val)"
                >
                  <SelectTrigger :data-testid="`host-group-assign-${wk.id}`" class="w-full cursor-pointer" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="UNGROUPED_SENTINEL">
                      {{ t('agents.hostGroupsModal.ungrouped') }}
                    </SelectItem>
                    <SelectItem v-for="groupName in draftGroups" :key="groupName" :value="groupName">
                      {{ groupName }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button :disabled="saving" type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.hostGroupsModal.cancel') }}
        </Button>
        <Button :disabled="saving" data-testid="host-groups-save-btn" type="button" @click="handleSave">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ saving ? t('agents.hostGroupsModal.saving') : t('agents.hostGroupsModal.save') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
