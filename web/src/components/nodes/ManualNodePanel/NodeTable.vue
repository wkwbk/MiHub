<script lang="ts" setup>
import { computed, defineAsyncComponent, inject, nextTick, ref } from 'vue';
import { Loader2 } from '@lucide/vue';
import type { ManualNodeItem } from '@/core/types.js';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import { MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import PanelPagination from '@/components/shared/PanelPagination.vue';
import SortingBanner from '@/components/shared/SortingBanner.vue';
import EmptyState from '@/components/ui/EmptyState.vue';
import { useI18n } from '@/i18n/index.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { type DragEndEvent, hasDragOrderChanged } from '@/composables/useSortingMode.js';
import { scrollToPaginationStart } from '@/utils/scroll.js';

const draggable = defineAsyncComponent(() => import('vuedraggable'));

const { t } = useI18n();
const dataStore = useDataStore();
const ctx = inject(MANUAL_NODE_PANEL_CTX)!;

const draggableModel = computed({
  get: () => ctx.draggableManualNodes,
  set: (val: ManualNodeItem[]) => ctx.reorder(val),
});

const listStartRef = ref<HTMLElement | null>(null);

const hasActiveAttrFilters = computed(() =>
  Boolean(ctx.attrFilters?.protocol || ctx.attrFilters?.country || ctx.attrFilters?.network),
);

const handleChangePage = (page: string | number) => {
  let p = parseInt(String(page), 10);
  if (isNaN(p)) return;
  if (p < 1) p = 1;
  if (p > ctx.totalPages) p = ctx.totalPages;
  if (p === ctx.currentPage) return;
  ctx.changePage(p);
  nextTick(() => {
    scrollToPaginationStart(listStartRef.value);
  });
};

const handleDragEnd = (evt: DragEndEvent) => {
  if (hasDragOrderChanged(evt)) {
    ctx.sortEnd();
  }
};
</script>

<template>
  <div v-if="ctx.manualNodes.length > 0" ref="listStartRef" :class="{ 'pb-48': ctx.isSelectionMode }">
    <div
      v-if="(ctx.searchTerm || hasActiveAttrFilters) && ctx.filteredNodes.length === 0"
      class="bezel-card"
      data-testid="manual-node-no-search-results"
    >
      <div class="bezel-card-inner px-6 py-12 text-center">
        <p class="text-sm font-medium text-fg">
          {{
            ctx.searchTerm
              ? t('manualNodes.noSearchResult', { keyword: ctx.searchTerm })
              : t('manualNodes.noFilterResult')
          }}
        </p>
        <button
          class="mt-3 inline-flex items-center justify-center rounded-md border border-line-strong bg-elevated-card px-3 py-1.5 text-xs font-medium text-fg transition-colors hover:border-line-strong hover:bg-hover hover:text-fg cursor-pointer"
          data-testid="clear-manual-node-search"
          type="button"
          @click="
            ctx.updateSearchTerm('');
            ctx.clearAttrFilters();
          "
        >
          {{ ctx.searchTerm ? t('actions.clearSearch') : t('manualNodes.clearAttrFilters') }}
        </button>
      </div>
    </div>

    <div v-if="ctx.isSorting">
      <SortingBanner
        :hint="t('manualNodes.sortingHint')"
        banner-test-id="node-sorting-banner"
        button-test-id="node-finish-sort"
        @finish="ctx.toggleSort()"
      />
      <draggable
        v-model="draggableModel"
        animation="300"
        class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-3 auto-rows-fr gap-4"
        ghost-class="opacity-50"
        item-key="id"
        tag="div"
        @end="handleDragEnd"
      >
        <template #item="{ element: node }">
          <div class="cursor-move h-full rounded-md border border-dashed border-sky-500/40 p-0.5">
            <ManualNodeCard
              :inspect-info="ctx.nodeInspectMap[node.id]"
              :is-pinging="ctx.pingingNodes.has(node.id)"
              :is-selected="ctx.selectedNodeIds.has(node.id)"
              :is-selection-mode="ctx.isSelectionMode"
              :node="node"
              :ping-result="ctx.pingResults[node.id]"
              class="pointer-events-none select-none"
              @delete="ctx.deleteNode(node.id)"
              @edit="ctx.editNode(node.id)"
              @ping="ctx.pingNode(node.id)"
              @toggle-select="ctx.toggleSelectNode(node.id)"
              @filter-tag="ctx.toggleTagFilter($event)"
            />
          </div>
        </template>
      </draggable>
    </div>

    <div
      v-else
      class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-3 auto-rows-fr gap-4"
    >
      <div
        v-for="(node, index) in ctx.paginatedNodes"
        :key="node.id"
        :style="{ '--delay-index': Math.min(index, 20) }"
        class="list-item-animation h-full"
      >
        <ManualNodeCard
          :has-probe-cores="Array.isArray(ctx.availableProbeCores) && ctx.availableProbeCores.length > 0"
          :inspect-info="ctx.nodeInspectMap[node.id]"
          :is-pinging="ctx.pingingNodes.has(node.id)"
          :is-selected="ctx.selectedNodeIds.has(node.id)"
          :is-selection-mode="ctx.isSelectionMode"
          :node="node"
          :ping-result="ctx.pingResults[node.id]"
          @delete="ctx.deleteNode(node.id)"
          @detail="ctx.detail(node)"
          @edit="ctx.editNode(node.id)"
          @inspect="ctx.inspectNode(node.id)"
          @ping="ctx.pingNode(node.id)"
          @speed-test="ctx.speedTestNode(node.id)"
          @toggle-select="ctx.toggleSelectNode(node.id)"
          @filter-tag="ctx.toggleTagFilter($event)"
          @filter-protocol="ctx.toggleProtocolFilter($event)"
          @filter-country="ctx.toggleCountryFilter($event)"
          @filter-network="ctx.toggleNetworkFilter($event)"
        />
      </div>
    </div>

    <PanelPagination
      v-if="!ctx.isSorting && ctx.filteredNodes.length > 0"
      :current-page="ctx.currentPage"
      :items-per-page="ctx.itemsPerPage"
      :show-items-per-page="true"
      :show-total-items="true"
      :total-items="ctx.filteredNodes.length"
      :total-pages="ctx.totalPages"
      variant="panel"
      @change-page="handleChangePage"
      @update:items-per-page="ctx.updateItemsPerPage($event)"
    />
  </div>
  <div v-else-if="dataStore.isLoading" class="bezel-card" data-testid="node-table-initial-loading">
    <div class="bezel-card-inner px-6 py-12 text-center text-xs text-fg-muted">
      <Loader2 class="mx-auto mb-2 h-5 w-5 animate-spin text-fg-muted" />
      <span>{{ t('common.loading') }}</span>
    </div>
  </div>
  <div v-else class="bezel-card">
    <div class="bezel-card-inner py-2">
      <EmptyState
        :description="t('manualNodes.emptyDesc')"
        :primary-action-label="t('manualNodes.createFirst')"
        :title="t('manualNodes.empty')"
        :total-count="0"
        icon="node"
        @primary-action="ctx.add()"
        @refresh="dataStore.fetchData(true)"
      />
    </div>
  </div>
</template>

<style scoped>
.cursor-move {
  cursor: move;
}
</style>
