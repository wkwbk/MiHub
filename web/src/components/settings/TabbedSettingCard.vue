<script lang="ts" setup>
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
    modelValue: string;
    tabs: TabbedSettingCardTab[];
    tabsTestId?: string;
  }>(),
  {
    description: '',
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
  <SettingCard :description="description" :title="title" flush>
    <template v-if="$slots.icon" #icon>
      <slot name="icon" />
    </template>
    <template v-if="$slots.actions" #actions>
      <slot name="actions" />
    </template>

    <div>
      <div class="border-b border-line-subtle p-3.5 sm:p-4">
        <Tabs :model-value="modelValue" @update:model-value="emit('update:modelValue', String($event))">
          <TabsList :class="['grid w-full', gridColsClass]" :data-testid="tabsTestId">
            <TabsTrigger v-for="tab in tabs" :key="tab.value" :data-testid="tab.testId" :value="tab.value">
              <span
                v-if="typeof tab.enabled === 'boolean'"
                :class="tab.enabled ? 'bg-emerald-500' : 'bg-line-strong'"
                class="h-1.5 w-1.5 rounded-full shrink-0"
              />
              <span>{{ tab.label }}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      <slot />
    </div>
  </SettingCard>
</template>
