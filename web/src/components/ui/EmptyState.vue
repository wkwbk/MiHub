<script lang="ts" setup>
import { type Component, computed, useSlots } from 'vue';
import { Folder, Inbox, Plus, RefreshCw, Search, Zap } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import { useI18n } from '@/i18n/index.js';

const props = withDefaults(
  defineProps<{
    filteredCount?: number;
    totalCount?: number;
    title?: string;
    description?: string;
    icon?: string;
    primaryActionLabel?: string;
    showRefresh?: boolean;
    hideTitle?: boolean;
    hideActions?: boolean;
  }>(),
  {
    filteredCount: 0,
    totalCount: 0,
    title: '',
    description: '',
    icon: 'search',
    primaryActionLabel: '',
    showRefresh: undefined,
    hideTitle: false,
    hideActions: false,
  },
);

const emit = defineEmits<{
  reset: [];
  refresh: [];
  'primary-action': [];
}>();
const { t } = useI18n();
const slots = useSlots();

const displayTitle = computed(() => {
  if (props.hideTitle) return '';
  if (props.title) return props.title;
  if (props.totalCount === 0) {
    return t('common.emptyNoData');
  } else if (props.filteredCount === 0) {
    return t('common.emptyNoResults');
  }
  return t('common.emptyNoContent');
});

const displayDescription = computed(() => {
  if (props.description) return props.description;
  if (slots.description) return '';
  if (props.hideTitle) return '';
  if (props.totalCount === 0) {
    return t('common.emptyNoDataDesc');
  } else if (props.filteredCount === 0) {
    return t('common.emptyNoResultsDesc');
  }
  return t('common.emptyNoContentDesc');
});

const showResetButton = computed(() => {
  return props.totalCount > 0 && props.filteredCount === 0;
});

const hasActionArea = computed(() => Boolean(slots.default) || !props.hideActions);

const iconComponents: Record<string, Component> = {
  search: Search,
  folder: Folder,
  node: Zap,
  default: Inbox,
};

const currentIcon = computed(() => iconComponents[props.icon] || iconComponents.default);
</script>

<template>
  <div aria-live="polite" class="flex flex-col items-center justify-center px-6 py-10 text-center" role="status">
    <div
      class="mb-5 flex h-10 w-10 items-center justify-center rounded-md border border-line bg-transparent text-fg-muted"
    >
      <slot name="icon">
        <component :is="currentIcon" aria-hidden="true" class="h-5 w-5" stroke-width="1.5" />
      </slot>
    </div>

    <div :class="hasActionArea ? 'mb-6' : ''" class="max-w-md space-y-1.5">
      <h3 v-if="displayTitle" class="text-base font-semibold text-fg">
        {{ displayTitle }}
      </h3>
      <slot name="description">
        <p v-if="displayDescription" class="text-xs leading-relaxed text-fg-muted">
          {{ displayDescription }}
        </p>
      </slot>
    </div>

    <div v-if="hasActionArea" class="flex flex-wrap items-center justify-center gap-2.5">
      <slot>
        <Button
          v-if="showResetButton"
          :aria-label="t('common.resetFiltersAria')"
          size="default"
          type="button"
          variant="secondary"
          @click="emit('reset')"
        >
          <RefreshCw aria-hidden="true" class="h-3.5 w-3.5" />
          {{ t('common.resetFilters') }}
        </Button>

        <template v-else-if="primaryActionLabel">
          <Button
            data-testid="empty-state-primary-action"
            size="default"
            type="button"
            variant="default"
            @click="emit('primary-action')"
          >
            <Plus aria-hidden="true" class="h-3.5 w-3.5" stroke-width="2" />
            {{ primaryActionLabel }}
          </Button>

          <Button
            v-if="showRefresh === true"
            :aria-label="t('common.refreshListAria')"
            size="default"
            type="button"
            variant="secondary"
            @click="emit('refresh')"
          >
            <RefreshCw aria-hidden="true" class="h-3.5 w-3.5" />
            {{ t('common.refreshList') }}
          </Button>
        </template>

        <Button
          v-else
          :aria-label="t('common.refreshListAria')"
          size="default"
          type="button"
          variant="default"
          @click="emit('refresh')"
        >
          <RefreshCw aria-hidden="true" class="h-3.5 w-3.5" />
          {{ t('common.refreshList') }}
        </Button>
      </slot>
    </div>

    <div
      v-if="totalCount > 0 && !slots.default"
      class="mt-6 rounded-md border border-line bg-transparent px-3 py-1.5 text-xs font-mono text-fg-muted"
    >
      <p>
        {{ t('common.filteredSummary', { total: totalCount, filtered: filteredCount }) }}
      </p>
    </div>
  </div>
</template>
