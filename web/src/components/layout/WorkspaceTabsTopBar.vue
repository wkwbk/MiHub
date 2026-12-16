<script lang="ts" setup>
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import type { WorkspaceTabOption } from '@/composables/useWorkspaceTabs.js';
import { useI18n } from '@/i18n/index.js';
import type { VNodeRef } from 'vue';

defineProps<{
  activeTab: string;
  tabs: readonly WorkspaceTabOption[];
  testIdPrefix: string;
  navLabel: string;
  setTabsWrapperRef: VNodeRef;
  canScrollLeft: boolean;
  canScrollRight: boolean;
  onTabChange: (value: string | number) => void;
  onPrefetchTab?: (tabId: string) => void;
  topBarTestId?: string;
  stackActionsOnMobile?: boolean;
}>();

const { t } = useI18n();
</script>

<template>
  <WorkspaceTopBar
    :data-testid="topBarTestId ?? `${testIdPrefix}-topbar`"
    :stack-actions-on-mobile="stackActionsOnMobile"
  >
    <div :ref="setTabsWrapperRef" class="relative min-w-0 max-w-full flex-1 -mb-px">
      <Tabs :model-value="activeTab" orientation="horizontal" @update:model-value="onTabChange">
        <TabsList
          :aria-label="navLabel"
          as="nav"
          class="flex flex-nowrap justify-start"
          :data-testid="`${testIdPrefix}-tablist`"
          variant="underline"
        >
          <TabsTrigger
            v-for="tab in tabs"
            :key="tab.id"
            :data-testid="`${testIdPrefix}-tab-${tab.id}`"
            :title="tab.label ?? (tab.labelKey ? t(tab.labelKey) : tab.id)"
            :value="tab.id"
            class="group shrink-0 px-2 sm:px-2.5"
            variant="underline"
            @focus="onPrefetchTab?.(tab.id)"
            @mouseenter="onPrefetchTab?.(tab.id)"
          >
            <component
              :is="tab.icon"
              v-if="tab.icon"
              class="hidden sm:block h-3.5 w-3.5 shrink-0"
              stroke-width="1.75"
            />
            <span class="truncate">{{ tab.label ?? (tab.labelKey ? t(tab.labelKey) : tab.id) }}</span>
          </TabsTrigger>
        </TabsList>
      </Tabs>
      <div
        v-if="canScrollLeft"
        aria-hidden="true"
        class="pointer-events-none lg:hidden absolute inset-y-0 left-0 w-6 app-chrome-fade-left"
      />
      <div
        v-if="canScrollRight"
        aria-hidden="true"
        class="pointer-events-none lg:hidden absolute inset-y-0 right-0 w-7 app-chrome-fade-right"
      />
    </div>
    <template v-if="$slots.actions" #actions>
      <slot name="actions" />
    </template>
  </WorkspaceTopBar>
</template>
