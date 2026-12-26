import { computed, inject, ref, watch, type Ref } from 'vue';
import { routerKey } from 'vue-router';
import type {
  CustomVisualRulesConfig,
  ManualNodeItem,
  ProfileConfig,
  ProfileSelfHostedSource,
  ProfileSubscriptionRef,
  SmartPreset,
  SubscriptionItem,
  TransformMode,
} from '@/core/types.js';
import {
  countLocalMatchedInbounds,
  hasAdvancedSelfHostedFilters,
  normalizeSelfHostedMode,
} from '@/core/domain/self-hosted-source.js';
import type { RecordConflictBannerModel } from '@/stores/data-store/types.js';
import { useDataStore } from '@/stores/useDataStore.js';
import type { EditableProfile } from '@/composables/useProfiles.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentInbounds, fetchAgentWorkers } from '@/lib/agent-api.js';
import type { InboundSpec, WorkerInfo } from '@/components/agents/types.js';
import { collectTags, getItemTags, matchesTagFilter, normalizeTagList } from '@/utils/tags.js';
import { filterManualNodes } from '@/composables/manual-nodes/filters.js';
import { getCountrySearchAliases } from '@/constants/manual-node-country-aliases.js';
import {
  ensureProfileLinkId,
  generateProfileLinkId,
  normalizeProfileIdentifier,
  validateProfileLinkId,
} from '@/core/domain/profile-link.js';
import { getProfileSubscriptionId } from '@/core/domain/profile-subscription-ref.js';
import { normalizeProfilePortalSocksOverrides } from '@/core/domain/multi-socks.js';
import { normalizeCustomVisualRules } from '@/core/domain/visual-rules-catalog.js';
import { isRemoteSubscriptionItem, isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { buildPanelPath } from '@/utils/panel-path.js';

export type ProfileModalTab = 'basic' | 'resources' | 'transform' | 'extensions';
export type ResourceAccordionKey = 'selfHosted' | 'manualNodes' | 'subscriptions' | 'subProfiles';
export type SelectionListName = 'subscriptions' | 'manualNodes' | 'subProfiles';

export interface ProfileModalProps {
  show: boolean;
  profile: EditableProfile | ProfileConfig | null;
  isNew: boolean;
  isSaving: boolean;
  allSubscriptions: SubscriptionItem[];
  allManualNodes: ManualNodeItem[];
  conflict: RecordConflictBannerModel | null;
}

export interface ProfileModalEmit {
  (event: 'update:show', value: boolean): void;
  (event: 'save', profile: EditableProfile): void;
  (event: 'reload-conflict'): void;
  (event: 'force-save-conflict', profile: EditableProfile): void;
}

function createDefaultSelfHostedSource(): ProfileSelfHostedSource {
  return {
    enabled: false,
    mode: 'selector',
    regions: [],
    workerTags: [],
    workerIds: [],
    protocols: [],
    cores: [],
    inboundTags: [],
    inboundIds: [],
    excludeInboundIds: [],
    tagMatchMode: 'any',
    skipOfflineWorkers: true,
    hostOverrideMode: 'both',
    includeClientless: true,
    nameTemplate: '',
  };
}

export function useProfileModalForm(
  props: ProfileModalProps,
  emit: ProfileModalEmit,
  modalBodyRef?: Ref<{ scrollTo?: (options?: ScrollToOptions | number, y?: number) => void } | null>,
) {
  const { t } = useI18n();
  const dataStore = useDataStore();
  const settingsStore = useSettingsStore();
  const toastStore = useToastStore();
  const router = inject(routerKey, null);

  const localProfile = ref<EditableProfile>({});
  const subscriptionSearchTerm = ref('');
  const subProfileSearchTerm = ref('');
  const nodeSearchTerm = ref('');
  const activeModalTab = ref<ProfileModalTab>('basic');
  const expandedResourceSections = ref<Record<ResourceAccordionKey, boolean>>({
    selfHosted: false,
    manualNodes: false,
    subscriptions: false,
    subProfiles: false,
  });
  const hasUserToggledResourceSection = ref(false);
  const activeSubscriptionTagFilters = ref<string[]>([]);
  const activeManualNodeTagFilters = ref<string[]>([]);
  const activeSubProfileTagFilters = ref<string[]>([]);
  const agentWorkers = ref<WorkerInfo[]>([]);
  const agentInbounds = ref<InboundSpec[]>([]);
  const selfHostedPreviewSummary = ref<{ totalInbounds: number; enabled: boolean } | null>(null);

  const isSelfHostedEmpty = computed(
    () => agentWorkers.value.length === 0 && !localProfile.value.selfHostedSource?.enabled,
  );

  function computeDefaultExpandedSections(
    profile?: EditableProfile | ProfileConfig | null,
  ): Record<ResourceAccordionKey, boolean> {
    const hasSelfHostedSelected = Boolean(profile?.selfHostedSource?.enabled);
    const hasNodesSelected = Boolean(profile?.manualNodes?.length);
    const hasSubsSelected = Boolean(profile?.subscriptions?.length);
    const hasSubProfsSelected = Boolean(profile?.subProfiles?.length);
    if (hasSelfHostedSelected || hasNodesSelected || hasSubsSelected || hasSubProfsSelected) {
      return {
        selfHosted: hasSelfHostedSelected,
        manualNodes: hasNodesSelected,
        subscriptions: hasSubsSelected,
        subProfiles: hasSubProfsSelected,
      };
    }
    const hasWorkers = agentWorkers.value.length > 0;
    const hasNodes = (props.allManualNodes?.length || 0) > 0;
    const hasSubs = selectableSubscriptions.value.length > 0;
    return {
      selfHosted: hasWorkers,
      manualNodes: !hasWorkers && hasNodes,
      subscriptions: !hasWorkers && !hasNodes && hasSubs,
      subProfiles: false,
    };
  }

  function toggleResourceSection(key: ResourceAccordionKey): void {
    hasUserToggledResourceSection.value = true;
    expandedResourceSections.value = {
      ...expandedResourceSections.value,
      [key]: !expandedResourceSections.value[key],
    };
  }

  const selfHostedBadgeLabel = computed(() => {
    const workers = agentWorkers.value || [];
    if (workers.length === 0) {
      return t('profileModal.selfHostedNoServers');
    }
    const sh = localProfile.value.selfHostedSource;
    if (sh?.enabled) {
      if (sh.mode === 'all') {
        return t('profileModal.selfHostedAllServers', { total: workers.length });
      }
      if ((sh.mode === 'manual' && (sh.inboundIds?.length || 0) > 0) || hasAdvancedSelfHostedFilters(sh)) {
        const matched =
          selfHostedPreviewSummary.value && selfHostedPreviewSummary.value.enabled
            ? selfHostedPreviewSummary.value.totalInbounds
            : countLocalMatchedInbounds(sh, workers, agentInbounds.value || []);
        return t('profileModal.selfHostedRuleFiltered', { count: matched });
      }
      const selectedWorkers = sh.workerIds?.length || 0;
      if (selectedWorkers > 0) {
        return t('profileModal.selfHostedSelectedWorkers', { selected: selectedWorkers, total: workers.length });
      }
    }
    return t('profileModal.selfHostedSelectedWorkers', { selected: 0, total: workers.length });
  });

  function navigateFromModal(subPath: string, query?: Record<string, string>): void {
    emit('update:show', false);
    const path = buildPanelPath(subPath);
    if (router && typeof router.push === 'function') {
      void router.push(query ? { path, query } : { path });
    }
  }

  async function loadSelfHostedMetaSafely() {
    try {
      const [wkRes, ibRes] = await Promise.all([
        fetchAgentWorkers<{ success?: boolean; workers?: WorkerInfo[] }>(),
        fetchAgentInbounds<{ success?: boolean; inbounds?: InboundSpec[] }>(),
      ]);
      if (wkRes?.success && Array.isArray(wkRes.workers)) {
        agentWorkers.value = wkRes.workers;
      }
      if (ibRes?.success && Array.isArray(ibRes.inbounds)) {
        agentInbounds.value = ibRes.inbounds;
      }
      if (!hasUserToggledResourceSection.value && totalSelectedResourcesCount.value === 0) {
        expandedResourceSections.value = computeDefaultExpandedSections(localProfile.value);
      }
    } catch {
      // Agent Hub 不可用或未初始化时保持静默降级
    }
  }

  const uiText = computed(() => ({
    prefixTitle: t('profileModal.nodeNameVisibility'),
    manualPrefixLabel: t('profileModal.manualPrefixText'),
    manualPrefixToggle: t('profileModal.manualNodeDisplay'),
    subscriptionPrefixToggle: t('profileModal.subscriptionPrefix'),
    enable: t('profiles.optionEnabled'),
    disable: t('profiles.optionDisabled'),
  }));

  const prefixToggleOptions = [
    { label: t('profiles.globalDefault'), value: null },
    { label: t('profiles.optionEnabled'), value: true },
    { label: t('profiles.optionDisabled'), value: false },
  ];

  const tagPrefixToggleOptions = [
    { label: t('profiles.globalDefault'), value: null },
    { label: t('profiles.optionEnabled'), value: true },
    { label: t('profiles.optionDisabled'), value: false },
  ];

  const storeProfiles = computed<ProfileConfig[]>(() => (dataStore.profiles || []) as ProfileConfig[]);
  const allProfileTags = computed(() => collectTags(storeProfiles.value, settingsStore.config.profileTagOrder || []));
  const manualNodeTags = computed(() =>
    collectTags(props.allManualNodes || [], settingsStore.config.manualNodeTagOrder || []),
  );
  const selectableSubscriptions = computed(() =>
    (props.allSubscriptions || []).filter((sub) => sub.enabled && isRemoteSubscriptionItem(sub)),
  );
  const subscriptionTags = computed(() =>
    collectTags(selectableSubscriptions.value, settingsStore.config.subscriptionTagOrder || []),
  );

  const filteredSubscriptions = computed(() => {
    const validSubs = selectableSubscriptions.value.filter((sub) =>
      matchesTagFilter(sub, activeSubscriptionTagFilters.value),
    );
    if (!subscriptionSearchTerm.value) {
      return validSubs;
    }
    const lowerCaseSearchTerm = subscriptionSearchTerm.value.toLowerCase();
    const alternativeTerms = getCountrySearchAliases(lowerCaseSearchTerm);

    return validSubs.filter((sub) => {
      const subNameLower = sub.name ? sub.name.toLowerCase() : '';
      if (subNameLower.includes(lowerCaseSearchTerm)) return true;
      const tags = getItemTags(sub);
      if (tags.some((tag) => tag.toLowerCase().includes(lowerCaseSearchTerm))) return true;
      for (const altTerm of alternativeTerms) {
        if (subNameLower.includes(altTerm.toLowerCase())) {
          return true;
        }
      }
      return false;
    });
  });

  const selectableSubProfiles = computed(() => {
    const currentId = localProfile.value?.id || props.profile?.id;
    return storeProfiles.value.filter((p) => {
      if (!p) return false;
      if (currentId && p.id === currentId) {
        return false;
      }
      return p.enabled !== false;
    });
  });

  const subProfileTags = computed(() =>
    collectTags(selectableSubProfiles.value, settingsStore.config.profileTagOrder || []),
  );

  const filteredSubProfiles = computed(() => {
    const list = selectableSubProfiles.value.filter((p) => matchesTagFilter(p, activeSubProfileTagFilters.value));
    if (!subProfileSearchTerm.value) {
      return list;
    }
    const lowerCaseSearchTerm = subProfileSearchTerm.value.toLowerCase();
    const alternativeTerms = getCountrySearchAliases(lowerCaseSearchTerm);

    return list.filter((p) => {
      const pNameLower = p.name ? p.name.toLowerCase() : '';
      const pDescLower = p.description ? p.description.toLowerCase() : '';
      const pLinkLower = p.linkId ? p.linkId.toLowerCase() : '';
      if (
        pNameLower.includes(lowerCaseSearchTerm) ||
        pDescLower.includes(lowerCaseSearchTerm) ||
        pLinkLower.includes(lowerCaseSearchTerm)
      ) {
        return true;
      }
      const tags = getItemTags(p);
      if (tags.some((tag) => tag.toLowerCase().includes(lowerCaseSearchTerm))) return true;
      for (const altTerm of alternativeTerms) {
        if (pNameLower.includes(altTerm.toLowerCase())) {
          return true;
        }
      }
      return false;
    });
  });

  const filteredManualNodes = computed(() =>
    filterManualNodes(props.allManualNodes || [], nodeSearchTerm.value, activeManualNodeTagFilters.value),
  );

  const totalSelectedResourcesCount = computed(
    () =>
      (localProfile.value.selfHostedSource?.enabled ? 1 : 0) +
      (localProfile.value.manualNodes?.length || 0) +
      (localProfile.value.subscriptions?.length || 0) +
      (localProfile.value.subProfiles?.length || 0),
  );

  const resourceSummaryLabel = computed(() => {
    const parts: string[] = [];
    if (localProfile.value.selfHostedSource?.enabled) {
      parts.push(t('profileModal.summarySelfHostedOn'));
    }
    const nodeCount = localProfile.value.manualNodes?.length || 0;
    if (nodeCount > 0) {
      parts.push(t('profileModal.summaryManualNodes', { count: nodeCount }));
    }
    const subCount = localProfile.value.subscriptions?.length || 0;
    if (subCount > 0) {
      parts.push(t('profileModal.summarySubscriptions', { count: subCount }));
    }
    const subProfileCount = localProfile.value.subProfiles?.length || 0;
    if (subProfileCount > 0) {
      parts.push(t('profileModal.summarySubProfiles', { count: subProfileCount }));
    }
    if (parts.length === 0) {
      return t('profileModal.summaryEmpty');
    }
    return parts.join(' · ');
  });

  const hasLinkIdError = computed(() => {
    const currentLinkId = normalizeProfileIdentifier(localProfile.value?.linkId);
    if (!currentLinkId) return false;
    const check = validateProfileLinkId(currentLinkId, {
      currentProfileId: localProfile.value?.id || '',
      profiles: storeProfiles.value,
    });
    return !check.valid;
  });

  const portalRedirectUrlError = computed(() => {
    const val = String(localProfile.value?.portalRedirectUrl || '').trim();
    if (!val) return '';
    return isValidHttpUrlString(val) ? '' : t('profileModal.invalidHttpUrl');
  });

  const multiSocksStartPortError = computed(() => {
    const raw = localProfile.value?.multiSocksStartPort;
    if (raw === '' || raw === null || raw === undefined || String(raw).trim() === '') return '';
    const num = Number(raw);
    return Number.isInteger(num) && num >= 1024 && num <= 60000 ? '' : t('profileModal.invalidPortRange');
  });

  const multiSocksMaxPortsError = computed(() => {
    const raw = localProfile.value?.multiSocksMaxPorts;
    if (raw === '' || raw === null || raw === undefined || String(raw).trim() === '') return '';
    const num = Number(raw);
    return Number.isInteger(num) && num >= 1 && num <= 65535 ? '' : t('profileModal.invalidMaxPortsRange');
  });

  const extensionsErrorMessage = computed(
    () => portalRedirectUrlError.value || multiSocksStartPortError.value || multiSocksMaxPortsError.value || '',
  );

  const hasExtensionsError = computed(() => Boolean(extensionsErrorMessage.value));

  const hasTransformOverrides = computed(() => {
    const p = localProfile.value;
    if (!p) return false;
    const prefix = p.prefixSettings;
    const hasPrefixOverride = Boolean(
      prefix &&
      (String(prefix.manualNodePrefix || '').trim() ||
        typeof prefix.enableManualNodes === 'boolean' ||
        typeof prefix.enableSubscriptions === 'boolean' ||
        typeof prefix.prependTagName === 'boolean'),
    );
    return Boolean(
      p.transformMode ||
      p.smartPreset ||
      String(p.templateConfig || '').trim() ||
      p.customVisualRules ||
      typeof p.enableUdp === 'boolean' ||
      typeof p.skipCertVerify === 'boolean' ||
      typeof p.enableRelay === 'boolean' ||
      String(p.expiresAt || '').trim() ||
      String(p.fetchMinInterval ?? '').trim() ||
      p.fetchLimitMode ||
      hasPrefixOverride ||
      (Array.isArray(p.operators) && p.operators.length > 0),
    );
  });

  const hasExtensionsOverrides = computed(() => {
    const p = localProfile.value;
    if (!p) return false;
    return Boolean(
      (p.portalMode && p.portalMode !== 'inherit') ||
      String(p.portalRedirectUrl || '').trim() ||
      String(p.portalNotice || '').trim() ||
      typeof p.multiSocksEnabled === 'boolean' ||
      typeof p.multiSocksLite === 'boolean' ||
      Boolean(p.multiSocksListen) ||
      String(p.multiSocksStartPort ?? '').trim() ||
      String(p.multiSocksMaxPorts ?? '').trim() ||
      String(p.multiSocksUsername || '').trim() ||
      String(p.multiSocksPassword || '').trim(),
    );
  });

  watch(activeModalTab, () => {
    modalBodyRef?.value?.scrollTo?.({ top: 0 });
  });

  watch(
    [() => props.show, () => props.profile],
    ([isShown, newProfile], prev) => {
      const justOpened = Boolean(isShown && (!prev || !prev[0]));
      const profileRefChanged = !prev || newProfile !== prev[1];
      if (!justOpened && !profileRefChanged) {
        return;
      }
      if (justOpened) {
        activeModalTab.value = 'basic';
        hasUserToggledResourceSection.value = false;
        expandedResourceSections.value = computeDefaultExpandedSections(newProfile);
        void loadSelfHostedMetaSafely();
      }
      if (newProfile) {
        const profileCopy = JSON.parse(JSON.stringify(newProfile));
        profileCopy.tags = getItemTags(profileCopy);
        if (profileCopy.expiresAt) {
          try {
            profileCopy.expiresAt = new Date(profileCopy.expiresAt).toISOString().split('T')[0];
          } catch (e) {
            console.error('Error parsing expiresAt date:', e);
            profileCopy.expiresAt = '';
          }
        }
        if (!profileCopy.prefixSettings || typeof profileCopy.prefixSettings !== 'object') {
          profileCopy.prefixSettings = {};
        }
        profileCopy.prefixSettings.enableManualNodes = profileCopy.prefixSettings.enableManualNodes ?? null;
        profileCopy.prefixSettings.enableSubscriptions = profileCopy.prefixSettings.enableSubscriptions ?? null;
        profileCopy.prefixSettings.manualNodePrefix = profileCopy.prefixSettings.manualNodePrefix ?? '';
        profileCopy.prefixSettings.prependTagName = profileCopy.prefixSettings.prependTagName ?? null;

        const rawMode = profileCopy.transformMode;
        profileCopy.transformMode = rawMode === 'smart' || rawMode === 'template' ? (rawMode as TransformMode) : null;

        const rawPreset = profileCopy.smartPreset;
        profileCopy.smartPreset =
          rawPreset === 'minimal' || rawPreset === 'balanced' || rawPreset === 'full'
            ? (rawPreset as SmartPreset)
            : null;

        profileCopy.templateConfig = typeof profileCopy.templateConfig === 'string' ? profileCopy.templateConfig : '';

        if (profileCopy.customVisualRules && typeof profileCopy.customVisualRules === 'object') {
          profileCopy.customVisualRules = normalizeCustomVisualRules(profileCopy.customVisualRules, {
            smartPreset: profileCopy.smartPreset || settingsStore.config?.smartPreset || 'balanced',
            allowEmptyName: true,
          });
        }

        profileCopy.enableUdp = typeof profileCopy.enableUdp === 'boolean' ? profileCopy.enableUdp : null;
        profileCopy.skipCertVerify =
          typeof profileCopy.skipCertVerify === 'boolean' ? profileCopy.skipCertVerify : null;
        profileCopy.enableRelay = typeof profileCopy.enableRelay === 'boolean' ? profileCopy.enableRelay : null;

        profileCopy.operators = Array.isArray(profileCopy.operators) ? profileCopy.operators : [];
        profileCopy.subProfiles = Array.isArray(profileCopy.subProfiles) ? profileCopy.subProfiles : [];
        if (profileCopy.selfHostedSource && typeof profileCopy.selfHostedSource === 'object') {
          const rawSh = profileCopy.selfHostedSource as ProfileSelfHostedSource;
          profileCopy.selfHostedSource = {
            ...createDefaultSelfHostedSource(),
            ...rawSh,
            mode: normalizeSelfHostedMode(rawSh.mode, rawSh.enabled),
            regions: Array.isArray(rawSh.regions) ? rawSh.regions : [],
            includeClientless: rawSh.includeClientless !== false,
          };
        } else {
          profileCopy.selfHostedSource = createDefaultSelfHostedSource();
        }
        profileCopy.notifyOnAccess = profileCopy.notifyOnAccess !== false;
        profileCopy.shortLink = typeof profileCopy.shortLink === 'string' ? profileCopy.shortLink : '';
        profileCopy.fetchMinInterval =
          profileCopy.fetchMinInterval === undefined || profileCopy.fetchMinInterval === null
            ? ''
            : String(profileCopy.fetchMinInterval);
        profileCopy.fetchLimitMode =
          profileCopy.fetchLimitMode === 'strict' || profileCopy.fetchLimitMode === 'cache'
            ? profileCopy.fetchLimitMode
            : '';
        Object.assign(profileCopy, normalizeProfilePortalSocksOverrides(profileCopy, { stringifyNumbers: true }));

        localProfile.value = ensureProfileLinkId(profileCopy) as EditableProfile;
      } else {
        localProfile.value = {
          name: '',
          enabled: true,
          subscriptions: [],
          subProfiles: [],
          manualNodes: [],
          selfHostedSource: createDefaultSelfHostedSource(),
          tags: [],
          linkId: generateProfileLinkId(),
          shortLink: '',
          expiresAt: '',
          fetchMinInterval: '',
          fetchLimitMode: '',
          portalMode: 'inherit',
          portalRedirectUrl: '',
          portalNotice: '',
          multiSocksEnabled: null,
          multiSocksLite: null,
          multiSocksStartPort: '',
          multiSocksListen: '',
          multiSocksUsername: '',
          multiSocksPassword: '',
          multiSocksMaxPorts: '',
          isPublic: true,
          notifyOnAccess: true,
          description: '',
          transformMode: null,
          smartPreset: null,
          templateConfig: '',
          customVisualRules: undefined,
          enableUdp: null,
          skipCertVerify: null,
          enableRelay: null,
          prefixSettings: {
            enableManualNodes: null,
            enableSubscriptions: null,
            manualNodePrefix: '',
            prependTagName: null,
          },
          operators: [],
        };
      }
    },
    { immediate: true },
  );

  function buildPreparedProfile(): EditableProfile {
    const profileToSave = JSON.parse(JSON.stringify(localProfile.value));
    profileToSave.tags = normalizeTagList(profileToSave.tags);
    if (profileToSave.expiresAt) {
      try {
        const date = new Date(profileToSave.expiresAt);
        date.setHours(23, 59, 59, 999);
        profileToSave.expiresAt = date.toISOString();
      } catch (e) {
        console.error('Error processing expiresAt date:', e);
        profileToSave.expiresAt = '';
      }
    }
    const rawFetchInterval = profileToSave.fetchMinInterval;
    if (rawFetchInterval === '' || rawFetchInterval === null || rawFetchInterval === undefined) {
      delete profileToSave.fetchMinInterval;
    } else {
      const parsed = Number.parseInt(String(rawFetchInterval), 10);
      if (Number.isNaN(parsed)) {
        delete profileToSave.fetchMinInterval;
      } else {
        profileToSave.fetchMinInterval = Math.min(1440, Math.max(0, parsed));
      }
    }
    if (profileToSave.fetchLimitMode !== 'strict' && profileToSave.fetchLimitMode !== 'cache') {
      delete profileToSave.fetchLimitMode;
    }
    Object.assign(profileToSave, normalizeProfilePortalSocksOverrides(profileToSave));

    const isValidMode = profileToSave.transformMode === 'smart' || profileToSave.transformMode === 'template';
    if (!isValidMode) {
      if (props.isNew) {
        delete profileToSave.transformMode;
      } else {
        profileToSave.transformMode = null;
      }
    }

    const isValidPreset =
      profileToSave.smartPreset === 'minimal' ||
      profileToSave.smartPreset === 'balanced' ||
      profileToSave.smartPreset === 'full';
    if (!isValidPreset) {
      if (props.isNew) {
        delete profileToSave.smartPreset;
      } else {
        profileToSave.smartPreset = null;
      }
    }

    if (typeof profileToSave.enableUdp !== 'boolean') {
      if (props.isNew) {
        delete profileToSave.enableUdp;
      } else {
        profileToSave.enableUdp = null;
      }
    }

    if (typeof profileToSave.skipCertVerify !== 'boolean') {
      if (props.isNew) {
        delete profileToSave.skipCertVerify;
      } else {
        profileToSave.skipCertVerify = null;
      }
    }

    if (typeof profileToSave.enableRelay !== 'boolean') {
      if (props.isNew) {
        delete profileToSave.enableRelay;
      } else {
        profileToSave.enableRelay = null;
      }
    }

    profileToSave.templateConfig = String(profileToSave.templateConfig || '').trim();

    if (profileToSave.customVisualRules && typeof profileToSave.customVisualRules === 'object') {
      const normalizedCvr = normalizeCustomVisualRules(profileToSave.customVisualRules, {
        smartPreset: (isValidPreset ? profileToSave.smartPreset : settingsStore.config?.smartPreset) || 'balanced',
        allowEmptyName: false,
      });
      const rawCvr = profileToSave.customVisualRules as CustomVisualRulesConfig;
      profileToSave.customVisualRules = {
        ...(Array.isArray(rawCvr.selectedRules) ? { selectedRules: normalizedCvr.selectedRules } : {}),
        customRules: normalizedCvr.customRules,
        groupByCountry: normalizedCvr.groupByCountry,
        includeAutoSelect: normalizedCvr.includeAutoSelect,
      };
    } else if (props.isNew) {
      delete profileToSave.customVisualRules;
    }

    if (profileToSave.selfHostedSource && typeof profileToSave.selfHostedSource === 'object') {
      const sh = profileToSave.selfHostedSource as ProfileSelfHostedSource;
      const normalizedMode = normalizeSelfHostedMode(sh.mode, sh.enabled);
      if (!sh.enabled) {
        profileToSave.selfHostedSource = { enabled: false, mode: normalizedMode };
      } else {
        profileToSave.selfHostedSource = {
          enabled: true,
          mode: normalizedMode,
          regions: Array.isArray(sh.regions) ? sh.regions : [],
          workerTags: Array.isArray(sh.workerTags) ? sh.workerTags : [],
          workerIds: Array.isArray(sh.workerIds) ? sh.workerIds : [],
          protocols: Array.isArray(sh.protocols) ? sh.protocols : [],
          cores: Array.isArray(sh.cores) ? sh.cores : [],
          inboundTags: Array.isArray(sh.inboundTags) ? sh.inboundTags : [],
          inboundIds: Array.isArray(sh.inboundIds) ? sh.inboundIds : [],
          excludeInboundIds: Array.isArray(sh.excludeInboundIds) ? sh.excludeInboundIds : [],
          tagMatchMode: sh.tagMatchMode === 'all' ? 'all' : 'any',
          skipOfflineWorkers: sh.skipOfflineWorkers !== false,
          hostOverrideMode:
            sh.hostOverrideMode === 'override_only' || sh.hostOverrideMode === 'direct_only'
              ? sh.hostOverrideMode
              : 'both',
          includeClientless: sh.includeClientless !== false,
          nameTemplate: typeof sh.nameTemplate === 'string' ? sh.nameTemplate.trim() : '',
        };
      }
    }
    return profileToSave as EditableProfile;
  }

  function validateBeforeSubmit(): boolean {
    if (!String(localProfile.value?.name || '').trim() || hasLinkIdError.value) {
      activeModalTab.value = 'basic';
      return true;
    }
    if (extensionsErrorMessage.value) {
      activeModalTab.value = 'extensions';
      toastStore.showToast(extensionsErrorMessage.value, 'error');
      return false;
    }
    return true;
  }

  const handleConfirm = () => {
    if (!validateBeforeSubmit()) return;
    emit('save', buildPreparedProfile());
  };

  const handleForceSaveConflict = () => {
    if (!validateBeforeSubmit()) return;
    emit('force-save-conflict', buildPreparedProfile());
  };

  const toggleSelection = (listName: SelectionListName, id: string) => {
    if (listName === 'subscriptions') {
      const list = (localProfile.value.subscriptions ??= []);
      const index = list.findIndex((item) => getProfileSubscriptionId(item) === id);
      if (index > -1) {
        list.splice(index, 1);
      } else {
        list.push(id);
      }
      return;
    }
    const list = (localProfile.value[listName] ??= []);
    const index = list.indexOf(id);
    if (index > -1) {
      list.splice(index, 1);
    } else {
      list.push(id);
    }
  };

  const handleSelectAll = (listName: SelectionListName, sourceArray: Array<{ id: string }>) => {
    if (listName === 'subscriptions') {
      const currentList = Array.isArray(localProfile.value.subscriptions) ? localProfile.value.subscriptions : [];
      const existingIds = new Set(currentList.map(getProfileSubscriptionId).filter(Boolean));
      const nextList = [...currentList];
      sourceArray.forEach((item) => {
        if (item?.id && !existingIds.has(item.id)) {
          existingIds.add(item.id);
          nextList.push(item.id);
        }
      });
      localProfile.value.subscriptions = nextList;
      return;
    }
    const currentSelection = new Set(localProfile.value[listName] || []);
    sourceArray.forEach((item) => currentSelection.add(item.id));
    localProfile.value[listName] = Array.from(currentSelection);
  };

  const handleDeselectAll = (listName: SelectionListName, sourceArray: Array<{ id: string }>) => {
    const sourceIdSet = new Set(sourceArray.map((item) => item.id));
    if (listName === 'subscriptions') {
      localProfile.value.subscriptions = (localProfile.value.subscriptions || []).filter(
        (entry) => !sourceIdSet.has(getProfileSubscriptionId(entry)),
      );
      return;
    }
    localProfile.value[listName] = (localProfile.value[listName] || []).filter((id) => !sourceIdSet.has(id));
  };

  function updateSelectedIds(listName: 'subscriptions', newIds: ProfileSubscriptionRef[]): void;
  function updateSelectedIds(listName: 'manualNodes' | 'subProfiles', newIds: string[]): void;
  function updateSelectedIds(listName: SelectionListName, newIds: Array<string | ProfileSubscriptionRef>): void {
    if (listName === 'subscriptions') {
      localProfile.value.subscriptions = newIds as ProfileSubscriptionRef[];
      return;
    }
    localProfile.value[listName] = newIds as string[];
  }

  return {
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
  };
}
