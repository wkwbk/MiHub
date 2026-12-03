<script setup lang="ts">
import { computed } from 'vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';

export interface TabbedSettingCardTab {
  value: string;
  label: string;
  enabled?: boolean;
  testId?: string;
}

const props = withDefaults(
  defineProps<{
    title: string;
    description?: string;
    tone?: string;
    modelValue: string;
    tabs: TabbedSettingCardTab[];
    tabsTestId?: string;
  }>(),
  {
    description: '',
    tone: 'indigo',
    tabsTestId: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const gridColsClass = computed(() => {
  switch (props.tabs.length) {
    case 3:
      return 'grid-cols-3';
    case 4:
      return 'grid-cols-4';
    default:
      return 'grid-cols-2';
  }
});
</script>

<template>
  <SettingCard :description="description" :title="title" :tone="tone">
    <template v-if="$slots.icon" #icon>
      <slot name="icon" />
    </template>
    <template v-if="$slots.actions" #actions>
      <slot name="actions" />
    </template>

    <div class="space-y-4">
      <Tabs :model-value="modelValue" @update:model-value="emit('update:modelValue', String($event))">
        <TabsList
          :class="['grid w-full gap-1 rounded-md border border-line bg-inset p-1', gridColsClass]"
          :data-testid="tabsTestId"
        >
          <TabsTrigger
            v-for="tab in tabs"
            :key="tab.value"
            :data-testid="tab.testId"
            :value="tab.value"
            class="min-h-8 gap-1.5 rounded-sm border border-transparent px-3 py-1.5 text-xs sm:text-[13px] transition-none hover:bg-hover hover:text-fg data-[state=active]:border-line-strong data-[state=active]:bg-active data-[state=active]:text-fg data-[state=active]:font-semibold"
          >
            <span
              v-if="typeof tab.enabled === 'boolean'"
              :class="tab.enabled ? 'bg-emerald-500' : 'bg-line-strong'"
              class="h-1.5 w-1.5 rounded-full shrink-0"
            />
            <span>{{ tab.label }}</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>

      <slot />
    </div>
  </SettingCard>
</template>
