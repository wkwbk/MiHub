<script lang="ts" setup>
import { computed, inject } from 'vue';
import { Plus, X } from '@lucide/vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import TagFilterBar from '@/components/shared/TagFilterBar.vue';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import NodeProbeControls from '@/components/nodes/NodeProbeControls.vue';
import { MANUAL_NODE_PANEL_CTX } from '@/components/nodes/ManualNodePanel/context.js';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { handleHorizontalWheelScroll } from '@/utils/desktop.js';
import { bindElementRef } from '@/utils/template-ref.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();
const ctx = inject(MANUAL_NODE_PANEL_CTX)!;

const isProbing = computed(() => ctx.isPingingAll || ctx.isInspectingNodes);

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
  <PanelHeaderCard
    :subtitle="t('manualNodes.subtitle')"
    :title="t('manualNodes.title')"
    actions-class="w-full min-w-0 sm:flex-nowrap"
    actions-test-id="manual-node-toolbar-actions"
    class="mb-4"
  >
    <template #meta>
      <Badge class="px-2 font-mono" size="sm" variant="default">
        {{ ctx.manualNodesCount }}
      </Badge>
    </template>

    <template #actions>
      <NodeProbeControls
        :disabled="ctx.manualNodesCount === 0"
        :is-agent-unavailable="ctx.availableProbeCores !== null && ctx.availableProbeCores.length === 0"
        :is-probing="isProbing"
        :preset="ctx.probePreset"
        :progress="ctx.probeProgress"
        :show-install-core="true"
        run-test-id="node-check-btn"
        select-test-id="manual-node-probe-preset-select"
        stop-test-id="manual-node-stop-probe-btn"
        @install-core="ctx.openCoreManager()"
        @run="ctx.runProbe()"
        @stop="ctx.stopProbing()"
        @update:preset="ctx.updateProbePreset($event)"
      />
      <Button class="shrink-0" size="sm" type="button" variant="default" @click="ctx.add()">
        <Plus class="h-3.5 w-3.5 shrink-0" stroke-width="2" />
        {{ t('actions.add') }}
      </Button>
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
          <DropdownMenuItem v-if="ctx.tags.length > 0" data-testid="manage-manual-node-tags" @select="ctx.manageTags()">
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
    </template>

    <template #tray>
      <div class="bezel-card-filter-tray">
        <SearchInput
          v-model="searchModel"
          :aria-label="t('manualNodes.searchLabel')"
          :clear-label="t('actions.clearSearch')"
          :count-text="`${ctx.filteredNodesCount}/${ctx.manualNodesCount}`"
          :disabled="ctx.isSorting"
          :placeholder="t('manualNodes.searchPlaceholder')"
          data-testid="manual-node-search"
        />

        <div
          v-if="ctx.tags.length > 0 || ctx.activeTagFilters.length > 0"
          class="flex w-full min-w-0 items-center gap-1.5 md:hidden"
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
          class="hidden md:flex w-full min-w-0 items-center gap-1.5"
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
          class="flex w-full min-w-0 items-center gap-1.5 overflow-x-auto no-scrollbar"
          data-testid="manual-node-attr-filters"
          @wheel="handleHorizontalWheelScroll"
          @scroll.passive="updateAttrScrollFade"
        >
          <FilterChip
            v-for="item in ctx.attributeOptions.protocols"
            :key="`proto-${item.value}`"
            :active="ctx.attrFilters?.protocol === item.value"
            :count="item.count"
            data-testid="attr-filter-protocol"
            @click="ctx.toggleProtocolFilter(item.value)"
          >
            <span class="font-mono">{{ item.label }}</span>
          </FilterChip>

          <span
            v-if="
              ctx.attributeOptions.protocols?.length > 0 &&
              (ctx.attributeOptions.networks?.length > 0 || ctx.attributeOptions.countries?.length > 0)
            "
            aria-hidden="true"
            class="mx-0.5 h-4 w-px shrink-0 bg-line"
          ></span>

          <FilterChip
            v-for="item in ctx.attributeOptions.networks"
            :key="`net-${item.value}`"
            :active="ctx.attrFilters?.network === item.value"
            :count="item.count"
            data-testid="attr-filter-network"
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
          </FilterChip>

          <span
            v-if="ctx.attributeOptions.networks?.length > 0 && ctx.attributeOptions.countries?.length > 0"
            aria-hidden="true"
            class="mx-0.5 h-4 w-px shrink-0 bg-line"
          ></span>

          <FilterChip
            v-for="item in ctx.attributeOptions.countries"
            :key="`country-${item.value}`"
            :active="ctx.attrFilters?.country === item.value"
            :count="item.count"
            data-testid="attr-filter-country"
            @click="ctx.toggleCountryFilter(item.value)"
          >
            <CountryFlag :code="item.value" decorative size="xs" />
            <span>{{ item.label }}</span>
          </FilterChip>

          <FilterChip
            v-if="hasActiveAttrFilters"
            class="gap-1"
            data-testid="clear-attr-filters-btn"
            variant="ghost"
            @click="ctx.clearAttrFilters()"
          >
            <X class="h-3.5 w-3.5" />
            {{ t('manualNodes.clearAttrFilters') }}
          </FilterChip>
        </div>
      </div>
    </template>
  </PanelHeaderCard>
</template>
