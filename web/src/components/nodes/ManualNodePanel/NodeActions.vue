<script lang="ts" setup>
import { computed, inject } from 'vue';
import { Loader2, Plus, Search, Square, X, Zap } from '@lucide/vue';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import TagFilterBar from '@/components/shared/TagFilterBar.vue';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { handleHorizontalWheelScroll } from '@/utils/desktop.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();
const ctx = inject(MANUAL_NODE_PANEL_CTX)!;

const activePresetLabel = computed(() => {
  switch (ctx.probePreset) {
    case 'inspect':
      return t('manualNodes.probePresetInspectShort');
    case 'standard':
      return t('manualNodes.probePresetStandardShort');
    case 'speed':
      return t('manualNodes.probePresetSpeedShort');
    default:
      return t('manualNodes.probePresetTcpingShort');
  }
});

const isProbing = computed(() => ctx.isPingingAll || ctx.isInspectingNodes);

const checkButtonLabel = computed(() =>
  isProbing.value && ctx.probeProgress.total > 0
    ? t('nodePreview.testingProgress', { done: ctx.probeProgress.done, total: ctx.probeProgress.total })
    : t('actions.nodeCheck'),
);

const hasAttrOptions = computed(() => {
  const opts = ctx.attributeOptions;
  return Boolean(
    opts &&
    ((opts.protocols && opts.protocols.length > 0) ||
      (opts.networks && opts.networks.length > 0) ||
      (opts.countries && opts.countries.length > 0)),
  );
});

const hasActiveAttrFilters = computed(() =>
  Boolean(ctx.attrFilters?.protocol || ctx.attrFilters?.country || ctx.attrFilters?.network),
);

const networkLabel = (net: string): string => {
  if (net === 'direct') return t('manualNodes.badgeDirect');
  if (net === 'cdn') return t('manualNodes.badgeCdn');
  if (net === 'relay') return t('manualNodes.badgeRelay');
  return net;
};

const searchModel = computed({
  get: () => ctx.searchTerm,
  set: (val: string) => ctx.updateSearchTerm(val),
});

const {
  scrollRef: attrScrollRef,
  scrollFadeClass: attrScrollFadeClass,
  updateScrollFade: updateAttrScrollFade,
} = useHorizontalScrollFade({
  deps: () => [
    ctx.attributeOptions?.protocols?.length,
    ctx.attributeOptions?.networks?.length,
    ctx.attributeOptions?.countries?.length,
    hasAttrOptions.value,
    hasActiveAttrFilters.value,
  ],
});
const setAttrScrollRef = bindElementRef(attrScrollRef);
</script>

<template>
  <div class="mb-4 min-w-0 rounded-md border border-line bg-surface card-shadow p-4">
    <div class="flex min-w-0 flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
      <div class="min-w-0 flex-1">
        <div class="flex min-w-0 flex-wrap items-center gap-3">
          <h2 class="text-lg font-semibold text-fg">
            {{ t('manualNodes.title') }}
          </h2>
          <span
            class="rounded-md border border-line bg-transparent px-2 py-0.5 text-xs font-mono font-medium text-fg-muted"
            >{{ ctx.manualNodesCount }}</span
          >
        </div>
        <p :title="t('manualNodes.subtitle')" class="mt-1 truncate text-xs text-fg-muted">
          {{ t('manualNodes.subtitle') }}
        </p>
      </div>
      <div
        class="flex w-full min-w-0 flex-wrap items-center justify-end gap-2 sm:w-auto sm:flex-nowrap lg:shrink-0"
        data-testid="manual-node-toolbar-actions"
      >
        <TooltipProvider :delay-duration="250">
          <Tooltip>
            <TooltipTrigger as-child>
              <button
                :disabled="isProbing || ctx.manualNodesCount === 0"
                class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:bg-transparent shadow-none"
                data-testid="node-check-btn"
                type="button"
                @click="ctx.openPing()"
              >
                <Loader2 v-if="isProbing" aria-hidden="true" class="h-3.5 w-3.5 shrink-0 animate-spin text-emerald-500" />
                <Zap v-else aria-hidden="true" class="h-3.5 w-3.5 shrink-0 text-emerald-500" stroke-width="1.75" />
                {{ checkButtonLabel }}
              </button>
            </TooltipTrigger>
            <TooltipContent>
              {{ t('manualNodes.probePresetTooltip', { preset: activePresetLabel }) }}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
        <button
          v-if="isProbing"
          class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted transition-colors hover:border-line-strong hover:bg-hover hover:text-fg shadow-none cursor-pointer"
          data-testid="manual-node-stop-probe-btn"
          type="button"
          @click="ctx.stopProbing()"
        >
          <Square aria-hidden="true" class="h-3 w-3 fill-current" />
          {{ t('nodePreview.stopTesting') }}
        </button>
        <button
          class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-md border border-transparent bg-accent text-xs font-semibold text-accent-fg transition-opacity hover:opacity-90 shadow-none cursor-pointer"
          @click="ctx.add()"
        >
          <Plus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
          {{ t('actions.add') }}
        </button>
        <MoreActionsMenu :aria-label="t('actions.bulkActions')" menu-width-class="w-48">
          <template #menu>
            <DropdownMenuItem
              :class="ctx.isSelectionMode ? 'text-fg font-semibold' : ''"
              @select="ctx.toggleSelectionMode()"
            >
              {{ ctx.isSelectionMode ? t('actions.exitBatch') : t('actions.bulkActions') }}
            </DropdownMenuItem>
            <DropdownMenuItem @select="ctx.importNodes()">
              {{ t('actions.importSubscription') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              :disabled="ctx.manualNodesCount === 0"
              data-testid="export-manual-nodes-btn"
              @select="ctx.openExport()"
            >
              {{ t('actions.exportNodes') }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              :disabled="ctx.manualNodesCount === 0"
              data-testid="batch-rename-manual-nodes-btn"
              @select="ctx.openBatchRename()"
            >
              {{ t('actions.batchRename') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              v-if="ctx.tags.length > 0"
              data-testid="manage-manual-node-tags"
              @select="ctx.manageTags()"
            >
              {{ t('actions.manageTags') }}
            </DropdownMenuItem>
            <DropdownMenuItem @select="ctx.deduplicate()">
              {{ t('actions.deduplicate') }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              :disabled="ctx.isInspectingNodes || ctx.manualNodesCount === 0"
              data-testid="inspect-all-nodes-btn"
              @select="ctx.inspectAll()"
            >
              {{ t('actions.refreshAllEntryIp') }}
            </DropdownMenuItem>
            <DropdownMenuItem @select="ctx.autoSort()">
              {{ t('actions.autoSort') }}
            </DropdownMenuItem>
            <DropdownMenuItem @select="ctx.sortByLatency()">
              {{ t('actions.sortByLatency') }}
            </DropdownMenuItem>
            <DropdownMenuItem @select="ctx.toggleSort()">
              {{ ctx.isSorting ? t('actions.finishSort') : t('actions.manualSort') }}
            </DropdownMenuItem>
            <DropdownMenuItem
              :disabled="ctx.isRefreshingData"
              data-testid="sync-manual-nodes-btn"
              @select="ctx.refresh()"
            >
              {{ t('actions.syncData') }}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" @select="ctx.deleteAll()">
              {{ t('actions.clearAll') }}
            </DropdownMenuItem>
          </template>
        </MoreActionsMenu>
      </div>
    </div>

    <div class="relative mt-4" data-testid="manual-node-search">
      <Search
        aria-hidden="true"
        class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle"
      />
      <input
        v-model="searchModel"
        :aria-label="t('manualNodes.searchLabel')"
        :disabled="ctx.isSorting"
        :placeholder="t('manualNodes.searchPlaceholder')"
        class="w-full rounded-md border border-line bg-transparent py-2 pl-9 pr-24 text-xs text-fg outline-none transition focus:border-line-strong disabled:cursor-not-allowed disabled:opacity-50 placeholder:text-fg-subtle"
        type="text"
      />
      <div v-if="ctx.searchTerm" class="absolute right-2.5 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
        <span class="pointer-events-none text-xs font-mono text-fg-muted">
          {{ ctx.filteredNodesCount }}/{{ ctx.manualNodesCount }}
        </span>
        <button
          :aria-label="t('actions.clearSearch')"
          class="rounded p-0.5 text-fg-muted transition-colors hover:bg-hover hover:text-fg cursor-pointer"
          type="button"
          @click="searchModel = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div
      v-if="ctx.tags.length > 0 || ctx.activeTagFilters.length > 0"
      class="mt-3 flex w-full min-w-0 items-center gap-1.5 md:hidden"
      data-testid="manual-node-mobile-tags"
    >
      <TagFilterBar
        :active-filters="ctx.activeTagFilters"
        :tags="ctx.tags"
        test-id-prefix="manual-node-mobile-tag"
        @update:active-filters="ctx.setTagFilters($event)"
      />
    </div>

    <div
      v-if="ctx.tags.length > 0 || ctx.activeTagFilters.length > 0"
      class="hidden md:flex w-full min-w-0 items-center gap-1.5 mt-3"
    >
      <TagFilterBar
        :active-filters="ctx.activeTagFilters"
        :tags="ctx.tags"
        test-id-prefix="manual-node-tag"
        @update:active-filters="ctx.setTagFilters($event)"
      />
    </div>

    <div
      v-if="hasAttrOptions || hasActiveAttrFilters"
      :ref="setAttrScrollRef"
      :class="attrScrollFadeClass"
      class="mt-2.5 flex w-full min-w-0 items-center gap-1.5 overflow-x-auto no-scrollbar"
      data-testid="manual-node-attr-filters"
      @wheel="handleHorizontalWheelScroll"
      @scroll.passive="updateAttrScrollFade"
    >
      <button
        v-for="item in ctx.attributeOptions.protocols"
        :key="`proto-${item.value}`"
        :class="
          ctx.attrFilters?.protocol === item.value
            ? 'bg-active text-fg border-line-strong font-semibold'
            : 'bg-transparent text-fg-muted border-line hover:text-fg hover:bg-hover'
        "
        class="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs leading-4 font-medium rounded-md transition-colors border shrink-0 whitespace-nowrap cursor-pointer"
        data-testid="attr-filter-protocol"
        type="button"
        @click="ctx.toggleProtocolFilter(item.value)"
      >
        <span class="font-mono">{{ item.label }}</span>
        <span class="font-mono text-xs leading-none text-fg-subtle">{{ item.count }}</span>
      </button>

      <span
        v-if="
          ctx.attributeOptions.protocols?.length > 0 &&
          (ctx.attributeOptions.networks?.length > 0 || ctx.attributeOptions.countries?.length > 0)
        "
        aria-hidden="true"
        class="mx-0.5 h-4 w-px shrink-0 bg-line"
      ></span>

      <button
        v-for="item in ctx.attributeOptions.networks"
        :key="`net-${item.value}`"
        :class="
          ctx.attrFilters?.network === item.value
            ? 'bg-active text-fg border-line-strong font-semibold'
            : 'bg-transparent text-fg-muted border-line hover:text-fg hover:bg-hover'
        "
        class="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs leading-4 font-medium rounded-md transition-colors border shrink-0 whitespace-nowrap cursor-pointer"
        data-testid="attr-filter-network"
        type="button"
        @click="ctx.toggleNetworkFilter(item.value)"
      >
        <span
          :class="{
            'bg-emerald-500': item.value === 'direct',
            'bg-sky-400': item.value === 'cdn',
            'bg-amber-500': item.value === 'relay',
          }"
          class="h-1.5 w-1.5 rounded-full shrink-0"
        ></span>
        <span>{{ networkLabel(item.value) }}</span>
        <span class="font-mono text-xs leading-none text-fg-subtle">{{ item.count }}</span>
      </button>

      <span
        v-if="ctx.attributeOptions.networks?.length > 0 && ctx.attributeOptions.countries?.length > 0"
        aria-hidden="true"
        class="mx-0.5 h-4 w-px shrink-0 bg-line"
      ></span>

      <button
        v-for="item in ctx.attributeOptions.countries"
        :key="`country-${item.value}`"
        :class="
          ctx.attrFilters?.country === item.value
            ? 'bg-active text-fg border-line-strong font-semibold'
            : 'bg-transparent text-fg-muted border-line hover:text-fg hover:bg-hover'
        "
        class="inline-flex items-center gap-1.5 px-2.5 py-1 text-xs leading-4 font-medium rounded-md transition-colors border shrink-0 whitespace-nowrap cursor-pointer"
        data-testid="attr-filter-country"
        type="button"
        @click="ctx.toggleCountryFilter(item.value)"
      >
        <CountryFlag :code="item.value" decorative size="xs" />
        <span>{{ item.label }}</span>
        <span class="font-mono text-xs leading-none text-fg-subtle">{{ item.count }}</span>
      </button>

      <button
        v-if="hasActiveAttrFilters"
        class="inline-flex items-center gap-1 px-2.5 py-1 text-xs leading-4 font-medium rounded-md border border-transparent text-fg-subtle transition-colors hover:bg-hover hover:text-fg shrink-0 whitespace-nowrap cursor-pointer"
        data-testid="clear-attr-filters-btn"
        type="button"
        @click="ctx.clearAttrFilters()"
      >
        <X class="h-3.5 w-3.5" />
        {{ t('manualNodes.clearAttrFilters') }}
      </button>
    </div>
  </div>
</template>
