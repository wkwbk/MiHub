<script lang="ts" setup>
import { computed } from 'vue';
import { getActivePinia } from 'pinia';
import { Check, Layers } from '@lucide/vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { useDataStore } from '@/stores/useDataStore.js';

const props = withDefaults(
  defineProps<{
    modelValue?: unknown;
    label?: string;
    hint?: string;
  }>(),
  {
    modelValue: () => [],
    label: '',
    hint: '',
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string[]];
}>();

const dataStore = getActivePinia() ? useDataStore() : null;
const profiles = computed(() => dataStore?.profiles || []);

const selectedIds = computed<string[]>(() =>
  Array.isArray(props.modelValue)
    ? props.modelValue.filter((id): id is string => typeof id === 'string' && Boolean(id.trim()))
    : [],
);

const isSelected = (profileId: string): boolean => selectedIds.value.includes(profileId);

const toggleProfile = (profileId: string) => {
  const next = isSelected(profileId)
    ? selectedIds.value.filter((id) => id !== profileId)
    : [...selectedIds.value, profileId];
  emit('update:modelValue', next);
};
</script>

<template>
  <div
    v-if="profiles.length > 0"
    class="rounded-md border border-line bg-transparent px-3 py-2.5"
    data-testid="profile-assign-selector"
  >
    <div class="flex items-center gap-1.5 text-xs font-medium text-fg-muted">
      <Layers class="h-3.5 w-3.5 shrink-0" />
      <span>{{ label }}</span>
      <SettingHelpTip v-if="hint" :content="hint" />
    </div>

    <div class="mt-2 flex flex-wrap gap-1.5">
      <FilterChip
        v-for="profile in profiles"
        :key="profile.id"
        :active="isSelected(profile.id)"
        :data-testid="`profile-assign-option-${profile.id}`"
        variant="subtle"
        @click="toggleProfile(profile.id)"
      >
        <Check v-if="isSelected(profile.id)" class="h-3 w-3 shrink-0" />
        <span>{{ profile.name || profile.id }}</span>
      </FilterChip>
    </div>
  </div>
</template>
