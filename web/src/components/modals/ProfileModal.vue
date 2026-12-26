<script lang="ts" setup>
import { ref } from 'vue';
import type { ManualNodeItem, ProfileConfig, SubscriptionItem } from '@/core/types.js';
import { ArrowRight, Boxes, ChevronDown, CloudDownload, Cpu, Folder, Loader2, Server } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import RecordConflictBanner from '@/components/ui/RecordConflictBanner.vue';
import type { RecordConflictBannerModel } from '@/stores/data-store/types.js';
import ProfileForm from '@/components/modals/ProfileModal/ProfileForm.vue';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import SubscriptionSelector from '@/components/modals/ProfileModal/SubscriptionSelector.vue';
import SubProfileSelector from '@/components/modals/ProfileModal/SubProfileSelector.vue';
import NodeSelector from '@/components/modals/ProfileModal/NodeSelector.vue';
import type { EditableProfile } from '@/composables/useProfiles.js';
import { useProfileModalForm, type ProfileModalTab } from '@/components/modals/ProfileModal/useProfileModalForm.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    profile?: EditableProfile | ProfileConfig | null;
    isNew?: boolean;
    isSaving?: boolean;
    allSubscriptions?: SubscriptionItem[];
    allManualNodes?: ManualNodeItem[];
    conflict?: RecordConflictBannerModel | null;
  }>(),
  {
    show: false,
    profile: null,
    isNew: false,
    isSaving: false,
    allSubscriptions: () => [],
    allManualNodes: () => [],
    conflict: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  save: [profile: EditableProfile];
  'reload-conflict': [];
  'force-save-conflict': [profile: EditableProfile];
}>();

const modalBodyRef = ref<{ scrollTo?: (options?: ScrollToOptions | number, y?: number) => void } | null>(null);

const {
  t,
  dataStore,
  localProfile,
  subscriptionSearchTerm,
  subProfileSearchTerm,
  nodeSearchTerm,
  activeModalTab,
  expandedResourceSections,
  activeSubscriptionTagFilters,
  activeManualNodeTagFilters,
  activeSubProfileTagFilters,
  agentWorkers,
  agentInbounds,
  selfHostedPreviewSummary,
  isSelfHostedEmpty,
  toggleResourceSection,
  selfHostedBadgeLabel,
  navigateFromModal,
  uiText,
  prefixToggleOptions,
  tagPrefixToggleOptions,
  storeProfiles,
  allProfileTags,
  manualNodeTags,
  selectableSubscriptions,
  subscriptionTags,
  filteredSubscriptions,
  selectableSubProfiles,
  subProfileTags,
  filteredSubProfiles,
  filteredManualNodes,
  totalSelectedResourcesCount,
  resourceSummaryLabel,
  hasLinkIdError,
  hasExtensionsError,
  hasTransformOverrides,
  hasExtensionsOverrides,
  handleConfirm,
  handleForceSaveConflict,
  toggleSelection,
  handleSelectAll,
  handleDeselectAll,
  updateSelectedIds,
} = useProfileModalForm(props, emit, modalBodyRef);
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Folder class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate">
                {{ isNew ? t('profiles.addTitle') : t('profiles.editTitle') }}
              </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted">
                {{ t('profiles.modalDescription') }}
              </p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogSubheader>
        <Tabs
          :model-value="activeModalTab"
          @update:model-value="
            (val) => {
              activeModalTab = val as ProfileModalTab;
            }
          "
        >
          <TabsList
            :aria-label="t('profileModal.sectionTabsAriaLabel')"
            class="flex w-full"
            data-testid="profile-modal-tabs"
            variant="modal"
          >
            <TabsTrigger data-testid="profile-tab-basic" value="basic" variant="modal">
              <span>{{ t('profileModal.sectionTabBasic') }}</span>
              <span
                v-if="hasLinkIdError"
                aria-hidden="true"
                class="h-1.5 w-1.5 rounded-full bg-red-500 shrink-0"
                data-testid="profile-tab-basic-error"
              ></span>
            </TabsTrigger>
            <TabsTrigger data-testid="profile-tab-resources" value="resources" variant="modal">
              <span>
                {{ t('profileModal.sectionTabResources')
                }}<span v-if="totalSelectedResourcesCount > 0" data-testid="profile-tab-resources-count">
                  ({{ totalSelectedResourcesCount }})</span
                >
              </span>
            </TabsTrigger>
            <TabsTrigger data-testid="profile-tab-transform" value="transform" variant="modal">
              <span>{{ t('profileModal.sectionTabTransform') }}</span>
              <span
                v-if="hasTransformOverrides"
                aria-hidden="true"
                class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"
                data-testid="profile-tab-transform-indicator"
              ></span>
            </TabsTrigger>
            <TabsTrigger data-testid="profile-tab-extensions" value="extensions" variant="modal">
              <span>{{ t('profileModal.sectionTabExtensions') }}</span>
              <span
                v-if="hasExtensionsError"
                aria-hidden="true"
                class="h-1.5 w-1.5 rounded-full bg-red-500 shrink-0"
                data-testid="profile-tab-extensions-error"
              ></span>
              <span
                v-else-if="hasExtensionsOverrides"
                aria-hidden="true"
                class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"
                data-testid="profile-tab-extensions-indicator"
              ></span>
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody ref="modalBodyRef" flush>
        <div v-if="localProfile">
          <div v-if="conflict" class="border-b border-line-subtle px-3.5 py-3 sm:px-4">
            <RecordConflictBanner
              :conflict="conflict"
              :is-saving="isSaving"
              @reload="emit('reload-conflict')"
              @force-save="handleForceSaveConflict"
            />
          </div>
          <ProfileForm
            v-model:local-profile="localProfile"
            :active-section="activeModalTab"
            :global-settings="dataStore.settings"
            :prefix-toggle-options="prefixToggleOptions"
            :profile-tags="allProfileTags"
            :tag-prefix-toggle-options="tagPrefixToggleOptions"
            :ui-text="uiText"
          />

          <!-- 资源选择区（单层通栏垂直折叠：自建节点 / 独立节点 / 机场订阅 / 引用其他订阅组） -->
          <div v-show="activeModalTab === 'resources'" data-testid="profile-section-resources">
            <div class="divide-y divide-line">
              <!-- 顶部 1 行已选来源汇总 -->
              <div
                class="flex flex-wrap items-center justify-between gap-2 bg-inset/30 px-3.5 sm:px-4 py-2.5 text-xs"
                data-testid="profile-resources-summary"
              >
                <span class="font-medium text-fg-muted">{{ t('profileModal.selectedSummaryPrefix') }}</span>
                <span class="text-fg font-medium">{{ resourceSummaryLabel }}</span>
              </div>

              <!-- 1. 自建节点 -->
              <div data-testid="profile-source-card-self-hosted">
                <div
                  v-if="isSelfHostedEmpty"
                  class="flex flex-wrap items-center justify-between gap-2 px-3.5 sm:px-4 py-3 text-xs"
                  data-testid="profile-source-empty-self-hosted"
                >
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div
                      class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-muted"
                    >
                      <Cpu class="h-3.5 w-3.5" />
                    </div>
                    <div class="min-w-0">
                      <span class="font-semibold text-fg">{{ t('profileModal.sourceSelfHostedTitle') }}</span>
                      <span class="ml-2 text-[11px] text-fg-subtle">{{ t('profileModal.noAvailableSelfHosted') }}</span>
                    </div>
                  </div>
                  <Button
                    data-testid="profile-source-goto-hosts"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="navigateFromModal('/hosts')"
                  >
                    <span>{{ t('profileModal.goAddSelfHosted') }}</span>
                    <ArrowRight class="h-3.5 w-3.5 shrink-0" />
                  </Button>
                </div>
                <template v-else>
                  <button
                    class="flex w-full items-center justify-between gap-3 px-3.5 sm:px-4 py-3 text-left hover:bg-hover/40 transition-colors cursor-pointer"
                    data-testid="profile-source-toggle-self-hosted"
                    type="button"
                    @click="toggleResourceSection('selfHosted')"
                  >
                    <div class="flex items-center gap-2.5 min-w-0">
                      <div
                        class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg"
                      >
                        <Cpu class="h-3.5 w-3.5" />
                      </div>
                      <span class="text-xs font-semibold text-fg shrink-0">{{
                        t('profileModal.sourceSelfHostedTitle')
                      }}</span>
                      <Badge
                        class="min-w-0 shrink max-w-full"
                        data-testid="profile-source-self-hosted-badge"
                        size="xs"
                        variant="muted"
                      >
                        <span class="truncate">{{ selfHostedBadgeLabel }}</span>
                      </Badge>
                    </div>
                    <ChevronDown
                      :class="expandedResourceSections.selfHosted ? 'rotate-180' : ''"
                      class="h-4 w-4 text-fg-muted transition-transform shrink-0"
                    />
                  </button>
                  <div
                    v-show="expandedResourceSections.selfHosted"
                    class="border-t border-line-subtle bg-inset/25 p-3.5 sm:p-4"
                  >
                    <SelfHostedSourceSelector
                      :inbounds="agentInbounds"
                      :model-value="localProfile.selfHostedSource"
                      :workers="agentWorkers"
                      @go-hosts="navigateFromModal('/hosts')"
                      @preview-summary="selfHostedPreviewSummary = $event"
                      @update:model-value="localProfile.selfHostedSource = $event"
                    />
                  </div>
                </template>
              </div>

              <!-- 2. 独立节点 -->
              <div data-testid="profile-source-card-nodes">
                <div
                  v-if="allManualNodes.length === 0"
                  class="flex flex-wrap items-center justify-between gap-2 px-3.5 sm:px-4 py-3 text-xs"
                >
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div
                      class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-muted"
                    >
                      <Server class="h-3.5 w-3.5" />
                    </div>
                    <div class="min-w-0">
                      <span class="font-semibold text-fg">{{ t('profileModal.tabManualNodes') }}</span>
                      <span class="ml-2 text-[11px] text-fg-subtle">{{ t('profileModal.noAvailableNodes') }}</span>
                    </div>
                  </div>
                  <Button
                    data-testid="profile-source-goto-nodes"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="navigateFromModal('/sources', { tab: 'nodes' })"
                  >
                    <span>{{ t('profileModal.goAddManualNode') }}</span>
                    <ArrowRight class="h-3.5 w-3.5 shrink-0" />
                  </Button>
                </div>
                <template v-else>
                  <button
                    class="flex w-full items-center justify-between gap-3 px-3.5 sm:px-4 py-3 text-left hover:bg-hover/40 transition-colors cursor-pointer"
                    data-testid="profile-source-toggle-nodes"
                    type="button"
                    @click="toggleResourceSection('manualNodes')"
                  >
                    <div class="flex items-center gap-2.5 min-w-0">
                      <div
                        class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg"
                      >
                        <Server class="h-3.5 w-3.5" />
                      </div>
                      <span class="text-xs font-semibold text-fg">{{ t('profileModal.tabManualNodes') }}</span>
                      <Badge size="xs" variant="muted">
                        {{
                          t('profileModal.selectedOutOfTotal', {
                            selected: localProfile.manualNodes?.length || 0,
                            total: allManualNodes.length,
                          })
                        }}
                      </Badge>
                    </div>
                    <ChevronDown
                      :class="expandedResourceSections.manualNodes ? 'rotate-180' : ''"
                      class="h-4 w-4 text-fg-muted transition-transform shrink-0"
                    />
                  </button>
                  <div
                    v-show="expandedResourceSections.manualNodes"
                    class="border-t border-line-subtle bg-inset/25 p-3.5 sm:p-4"
                  >
                    <NodeSelector
                      :active-tag-filters="activeManualNodeTagFilters"
                      :filtered-nodes="filteredManualNodes"
                      :nodes="allManualNodes"
                      :search-term="nodeSearchTerm"
                      :selected-ids="localProfile.manualNodes || []"
                      :tags="manualNodeTags"
                      layout="split"
                      @update:search-term="nodeSearchTerm = $event"
                      @update:tag-filters="activeManualNodeTagFilters = $event"
                      @update:selected-ids="updateSelectedIds('manualNodes', $event)"
                      @toggle-selection="toggleSelection('manualNodes', $event)"
                      @select-all="handleSelectAll('manualNodes', filteredManualNodes)"
                      @deselect-all="handleDeselectAll('manualNodes', filteredManualNodes)"
                    />
                  </div>
                </template>
              </div>

              <!-- 3. 机场订阅 -->
              <div data-testid="profile-source-card-subscriptions">
                <div
                  v-if="selectableSubscriptions.length === 0"
                  class="flex flex-wrap items-center justify-between gap-2 px-3.5 sm:px-4 py-3 text-xs"
                >
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div
                      class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-muted"
                    >
                      <Boxes class="h-3.5 w-3.5" />
                    </div>
                    <div class="min-w-0">
                      <span class="font-semibold text-fg">{{ t('profileModal.tabSubscriptions') }}</span>
                      <span class="ml-2 text-[11px] text-fg-subtle">{{
                        t('profileModal.noAvailableSubscriptions')
                      }}</span>
                    </div>
                  </div>
                  <Button
                    data-testid="profile-source-goto-airports"
                    size="sm"
                    type="button"
                    variant="secondary"
                    @click="navigateFromModal('/sources', { tab: 'airports' })"
                  >
                    <span>{{ t('profileModal.goAddAirport') }}</span>
                    <ArrowRight class="h-3.5 w-3.5 shrink-0" />
                  </Button>
                </div>
                <template v-else>
                  <button
                    class="flex w-full items-center justify-between gap-3 px-3.5 sm:px-4 py-3 text-left hover:bg-hover/40 transition-colors cursor-pointer"
                    data-testid="profile-source-toggle-subscriptions"
                    type="button"
                    @click="toggleResourceSection('subscriptions')"
                  >
                    <div class="flex items-center gap-2.5 min-w-0">
                      <div
                        class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg"
                      >
                        <Boxes class="h-3.5 w-3.5" />
                      </div>
                      <span class="text-xs font-semibold text-fg">{{ t('profileModal.tabSubscriptions') }}</span>
                      <Badge size="xs" variant="muted">
                        {{
                          t('profileModal.selectedOutOfTotal', {
                            selected: localProfile.subscriptions?.length || 0,
                            total: selectableSubscriptions.length,
                          })
                        }}
                      </Badge>
                    </div>
                    <ChevronDown
                      :class="expandedResourceSections.subscriptions ? 'rotate-180' : ''"
                      class="h-4 w-4 text-fg-muted transition-transform shrink-0"
                    />
                  </button>
                  <div
                    v-show="expandedResourceSections.subscriptions"
                    class="border-t border-line-subtle bg-inset/25 p-3.5 sm:p-4"
                  >
                    <SubscriptionSelector
                      :active-tag-filters="activeSubscriptionTagFilters"
                      :filtered-subscriptions="filteredSubscriptions"
                      :selected-ids="localProfile.subscriptions || []"
                      :subscriptions="selectableSubscriptions"
                      :tags="subscriptionTags"
                      layout="split"
                      :search-term="subscriptionSearchTerm"
                      @update:search-term="subscriptionSearchTerm = $event"
                      @update:tag-filters="activeSubscriptionTagFilters = $event"
                      @update:selected-ids="updateSelectedIds('subscriptions', $event)"
                      @toggle-selection="toggleSelection('subscriptions', $event)"
                      @select-all="handleSelectAll('subscriptions', filteredSubscriptions)"
                      @deselect-all="handleDeselectAll('subscriptions', filteredSubscriptions)"
                    />
                  </div>
                </template>
              </div>

              <!-- 4. 引用其他订阅组 -->
              <div data-testid="profile-source-card-sub-profiles">
                <div
                  v-if="selectableSubProfiles.length === 0"
                  class="flex flex-wrap items-center justify-between gap-2 px-3.5 sm:px-4 py-3 text-xs"
                  data-testid="profile-source-empty-sub-profiles"
                >
                  <div class="flex items-center gap-2.5 min-w-0">
                    <div
                      class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg-muted"
                    >
                      <CloudDownload class="h-3.5 w-3.5" />
                    </div>
                    <div class="min-w-0">
                      <span class="font-semibold text-fg">{{ t('profileModal.tabSubProfiles') }}</span>
                      <span class="ml-2 text-[11px] text-fg-subtle">{{
                        t('profileModal.noAvailableSubProfiles')
                      }}</span>
                    </div>
                  </div>
                </div>
                <template v-else>
                  <button
                    class="flex w-full items-center justify-between gap-3 px-3.5 sm:px-4 py-3 text-left hover:bg-hover/40 transition-colors cursor-pointer"
                    data-testid="profile-source-toggle-sub-profiles"
                    type="button"
                    @click="toggleResourceSection('subProfiles')"
                  >
                    <div class="flex items-center gap-2.5 min-w-0">
                      <div
                        class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-inset text-fg"
                      >
                        <CloudDownload class="h-3.5 w-3.5" />
                      </div>
                      <span class="text-xs font-semibold text-fg">{{ t('profileModal.tabSubProfiles') }}</span>
                      <Badge size="xs" variant="muted">
                        {{
                          t('profileModal.selectedOutOfTotal', {
                            selected: localProfile.subProfiles?.length || 0,
                            total: selectableSubProfiles.length,
                          })
                        }}
                      </Badge>
                    </div>
                    <ChevronDown
                      :class="expandedResourceSections.subProfiles ? 'rotate-180' : ''"
                      class="h-4 w-4 text-fg-muted transition-transform shrink-0"
                    />
                  </button>
                  <div
                    v-show="expandedResourceSections.subProfiles"
                    class="border-t border-line-subtle bg-inset/25 p-3.5 sm:p-4"
                  >
                    <SubProfileSelector
                      :active-tag-filters="activeSubProfileTagFilters"
                      :all-profiles="storeProfiles"
                      :filtered-profiles="filteredSubProfiles"
                      :profiles="selectableSubProfiles"
                      :search-term="subProfileSearchTerm"
                      :selected-ids="localProfile.subProfiles || []"
                      :tags="subProfileTags"
                      :target-profile-id="localProfile.id || props.profile?.id || ''"
                      layout="split"
                      @update:search-term="subProfileSearchTerm = $event"
                      @update:tag-filters="activeSubProfileTagFilters = $event"
                      @update:selected-ids="updateSelectedIds('subProfiles', $event)"
                      @toggle-selection="toggleSelection('subProfiles', $event)"
                      @select-all="handleSelectAll('subProfiles', $event)"
                      @deselect-all="handleDeselectAll('subProfiles', filteredSubProfiles)"
                    />
                  </div>
                </template>
              </div>
            </div>
          </div>
        </div>
      </DialogBody>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="Boolean(isSaving)"
          data-testid="profile-modal-confirm"
          type="button"
          variant="default"
          @click="handleConfirm"
        >
          <Loader2 v-if="Boolean(isSaving)" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('actions.confirm') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
