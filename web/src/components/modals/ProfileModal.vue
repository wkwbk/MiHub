<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import type {
  CustomVisualRulesConfig,
  ManualNodeItem,
  ProfileConfig,
  ProfileExternalBackend,
  ProfileSelfHostedSource,
  ProfileSubscriptionRef,
  SmartPreset,
  SubscriptionItem,
  TransformMode,
} from '@/core/types.js';
import { Folder, Loader2 } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import RecordConflictBanner from '@/components/ui/RecordConflictBanner.vue';
import type { RecordConflictBannerModel } from '@/stores/useDataStore.js';
import { useDataStore } from '@/stores/useDataStore.js';
import ProfileForm from '@/components/modals/ProfileModal/ProfileForm.vue';
import SelfHostedSourceSelector from '@/components/modals/ProfileModal/SelfHostedSourceSelector.vue';
import SubscriptionSelector from '@/components/modals/ProfileModal/SubscriptionSelector.vue';
import SubProfileSelector from '@/components/modals/ProfileModal/SubProfileSelector.vue';
import NodeSelector from '@/components/modals/ProfileModal/NodeSelector.vue';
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

const { t } = useI18n();
const dataStore = useDataStore();
const settingsStore = useSettingsStore();
const toastStore = useToastStore();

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

type ProfileModalTab = 'basic' | 'resources' | 'transform' | 'extensions';

const localProfile = ref<EditableProfile>({});
const subscriptionSearchTerm = ref('');
const subProfileSearchTerm = ref('');
const nodeSearchTerm = ref('');
const activeModalTab = ref<ProfileModalTab>('basic');
const modalBodyRef = ref<HTMLElement | null>(null);
const activeResourceTab = ref<'selfHosted' | 'subscriptions' | 'manualNodes' | 'subProfiles' | 'all'>('selfHosted');
const activeSubscriptionTagFilters = ref<string[]>([]);
const activeManualNodeTagFilters = ref<string[]>([]);
const activeSubProfileTagFilters = ref<string[]>([]);
const agentWorkers = ref<WorkerInfo[]>([]);
const agentInbounds = ref<InboundSpec[]>([]);

function createDefaultSelfHostedSource(): ProfileSelfHostedSource {
  return {
    enabled: false,
    mode: 'all',
    workerGroups: [],
    workerRegions: [],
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
    includeClientless: false,
    nameTemplate: '',
  };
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

const selectableSubscriptions = computed(() => {
  return (props.allSubscriptions || []).filter((sub) => sub.enabled && isRemoteSubscriptionItem(sub));
});

const subscriptionTags = computed(() => {
  return collectTags(selectableSubscriptions.value, settingsStore.config.subscriptionTagOrder || []);
});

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

const filteredManualNodes = computed(() => {
  return filterManualNodes(props.allManualNodes || [], nodeSearchTerm.value, activeManualNodeTagFilters.value);
});

const totalSelectedResourcesCount = computed(
  () =>
    (localProfile.value.manualNodes?.length || 0) +
    (localProfile.value.subscriptions?.length || 0) +
    (localProfile.value.subProfiles?.length || 0),
);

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
  const ext = p.externalBackend;
  const hasExtOverride = Boolean(
    ext &&
    (String(ext.url || '').trim() ||
      String(ext.templateUrl || '').trim() ||
      typeof ext.sort === 'boolean' ||
      typeof ext.tfo === 'boolean' ||
      typeof ext.list === 'boolean'),
  );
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
    hasExtOverride ||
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
  modalBodyRef.value?.scrollTo?.({ top: 0 });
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
      activeResourceTab.value = 'selfHosted';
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
      profileCopy.transformMode =
        rawMode === 'smart' || rawMode === 'template' || rawMode === 'external' ? (rawMode as TransformMode) : null;

      const rawPreset = profileCopy.smartPreset;
      profileCopy.smartPreset =
        rawPreset === 'minimal' || rawPreset === 'balanced' || rawPreset === 'full' ? (rawPreset as SmartPreset) : null;

      profileCopy.templateConfig = typeof profileCopy.templateConfig === 'string' ? profileCopy.templateConfig : '';

      if (profileCopy.customVisualRules && typeof profileCopy.customVisualRules === 'object') {
        profileCopy.customVisualRules = normalizeCustomVisualRules(profileCopy.customVisualRules, {
          smartPreset: profileCopy.smartPreset || settingsStore.config?.smartPreset || 'balanced',
          allowEmptyName: true,
        });
      }

      const rawExt =
        profileCopy.externalBackend && typeof profileCopy.externalBackend === 'object'
          ? (profileCopy.externalBackend as Record<string, unknown>)
          : {};
      profileCopy.externalBackend = {
        url: typeof rawExt.url === 'string' ? rawExt.url : '',
        templateUrl: typeof rawExt.templateUrl === 'string' ? rawExt.templateUrl : '',
        sort: typeof rawExt.sort === 'boolean' ? rawExt.sort : null,
        tfo: typeof rawExt.tfo === 'boolean' ? rawExt.tfo : null,
        list: typeof rawExt.list === 'boolean' ? rawExt.list : null,
      } as ProfileExternalBackend;

      profileCopy.enableUdp = typeof profileCopy.enableUdp === 'boolean' ? profileCopy.enableUdp : null;
      profileCopy.skipCertVerify = typeof profileCopy.skipCertVerify === 'boolean' ? profileCopy.skipCertVerify : null;
      profileCopy.enableRelay = typeof profileCopy.enableRelay === 'boolean' ? profileCopy.enableRelay : null;

      profileCopy.operators = Array.isArray(profileCopy.operators) ? profileCopy.operators : [];

      profileCopy.subProfiles = Array.isArray(profileCopy.subProfiles) ? profileCopy.subProfiles : [];
      profileCopy.selfHostedSource =
        profileCopy.selfHostedSource && typeof profileCopy.selfHostedSource === 'object'
          ? { ...createDefaultSelfHostedSource(), ...profileCopy.selfHostedSource }
          : createDefaultSelfHostedSource();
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
        externalBackend: {
          url: '',
          templateUrl: '',
          sort: null,
          tfo: null,
          list: null,
        },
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

  const isValidMode =
    profileToSave.transformMode === 'smart' ||
    profileToSave.transformMode === 'template' ||
    profileToSave.transformMode === 'external';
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

  if (profileToSave.externalBackend && typeof profileToSave.externalBackend === 'object') {
    const ext = profileToSave.externalBackend as ProfileExternalBackend;
    const normalizedExt: ProfileExternalBackend = {
      url: String(ext.url ?? '').trim(),
      templateUrl: String(ext.templateUrl ?? '').trim(),
      sort: typeof ext.sort === 'boolean' ? ext.sort : null,
      tfo: typeof ext.tfo === 'boolean' ? ext.tfo : null,
      list: typeof ext.list === 'boolean' ? ext.list : null,
    };
    const isExtEmpty =
      !normalizedExt.url &&
      !normalizedExt.templateUrl &&
      normalizedExt.sort === null &&
      normalizedExt.tfo === null &&
      normalizedExt.list === null;
    if (isExtEmpty) {
      if (props.isNew) {
        delete profileToSave.externalBackend;
      } else {
        profileToSave.externalBackend = null;
      }
    } else {
      profileToSave.externalBackend = normalizedExt;
    }
  }

  if (profileToSave.selfHostedSource && typeof profileToSave.selfHostedSource === 'object') {
    const sh = profileToSave.selfHostedSource as ProfileSelfHostedSource;
    if (!sh.enabled) {
      profileToSave.selfHostedSource = { enabled: false, mode: sh.mode || 'all' };
    } else {
      profileToSave.selfHostedSource = {
        enabled: true,
        mode: sh.mode === 'filter' || sh.mode === 'manual' ? sh.mode : 'all',
        workerGroups: Array.isArray(sh.workerGroups) ? sh.workerGroups : [],
        workerRegions: Array.isArray(sh.workerRegions) ? sh.workerRegions : [],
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
        includeClientless: Boolean(sh.includeClientless),
        nameTemplate: typeof sh.nameTemplate === 'string' ? sh.nameTemplate.trim() : '',
      };
    }
  }
  delete profileToSave.agentUserId;
  delete profileToSave.agentAutoSync;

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

type SelectionListName = 'subscriptions' | 'manualNodes' | 'subProfiles';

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
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" class="md:min-h-[620px]" size="7xl">
      <DialogHeader>
        <div class="flex items-center gap-3">
          <Folder class="h-5 w-5 text-fg-muted shrink-0" />
          <div>
            <DialogTitle>
              {{ isNew ? t('profiles.addTitle') : t('profiles.editTitle') }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ t('profiles.modalDescription') }}
            </p>
          </div>
        </div>
      </DialogHeader>

      <div class="shrink-0 border-b border-line px-4 py-2.5 sm:px-6">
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
              <span>{{ t('profileModal.sectionTabResources') }}</span>
              <span
                v-if="totalSelectedResourcesCount > 0"
                class="px-1.5 py-0.5 rounded-full font-mono text-[11px] leading-none border border-line bg-transparent text-fg-muted font-semibold"
                data-testid="profile-tab-resources-count"
              >
                {{ totalSelectedResourcesCount }}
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
      </div>

      <div
        ref="modalBodyRef"
        class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5"
      >
        <div v-if="localProfile" class="space-y-4">
          <RecordConflictBanner
            :conflict="conflict"
            :is-saving="isSaving"
            @reload="emit('reload-conflict')"
            @force-save="handleForceSaveConflict"
          />
          <ProfileForm
            v-model:local-profile="localProfile"
            :active-section="activeModalTab"
            :global-settings="dataStore.settings"
            :prefix-toggle-options="prefixToggleOptions"
            :profile-tags="allProfileTags"
            :tag-prefix-toggle-options="tagPrefixToggleOptions"
            :ui-text="uiText"
          />

          <!-- 资源选择区（自建主机源 / 订阅源 / 手工节点 / 嵌套订阅组） -->
          <div v-show="activeModalTab === 'resources'" class="space-y-4" data-testid="profile-section-resources">
            <div class="border-b border-line">
              <nav
                :aria-label="t('profileModal.tabsAriaLabel')"
                class="-mb-px flex items-center gap-1 sm:gap-2 overflow-x-auto no-scrollbar"
              >
                <button
                  :class="[
                    activeResourceTab === 'selfHosted'
                      ? 'text-fg font-semibold'
                      : 'text-fg-muted hover:text-fg font-medium',
                    'relative shrink-0 whitespace-nowrap pb-2.5 pt-1.5 px-3 rounded-t-md! rounded-b-none! text-xs flex items-center gap-1.5 transition-colors cursor-pointer',
                  ]"
                  data-testid="profile-resource-tab-self-hosted"
                  type="button"
                  @click="activeResourceTab = 'selfHosted'"
                >
                  <span>自建主机源</span>
                  <span
                    v-if="localProfile.selfHostedSource?.enabled"
                    class="h-1.5 w-1.5 rounded-full bg-emerald-500"
                  />
                  <span
                    v-if="activeResourceTab === 'selfHosted'"
                    class="absolute inset-x-0 bottom-0 h-0.5 bg-accent"
                  ></span>
                </button>

                <button
                  :class="[
                    activeResourceTab === 'subscriptions'
                      ? 'text-fg font-semibold'
                      : 'text-fg-muted hover:text-fg font-medium',
                    'relative shrink-0 whitespace-nowrap pb-2.5 pt-1.5 px-3 rounded-t-md! rounded-b-none! text-xs flex items-center gap-1.5 transition-colors cursor-pointer',
                  ]"
                  type="button"
                  @click="activeResourceTab = 'subscriptions'"
                >
                  <span>{{ t('profileModal.tabSubscriptions') }}</span>
                  <span
                    v-if="localProfile.subscriptions?.length"
                    :class="
                      activeResourceTab === 'subscriptions' ? 'border-line-strong text-fg' : 'border-line text-fg-muted'
                    "
                    class="px-1.5 py-0.5 rounded-full font-mono text-xs leading-none border bg-transparent font-semibold"
                  >
                    {{ localProfile.subscriptions.length }}
                  </span>
                  <span
                    v-if="activeResourceTab === 'subscriptions'"
                    class="absolute inset-x-0 bottom-0 h-0.5 bg-accent"
                  ></span>
                </button>

                <button
                  :class="[
                    activeResourceTab === 'manualNodes'
                      ? 'text-fg font-semibold'
                      : 'text-fg-muted hover:text-fg font-medium',
                    'relative shrink-0 whitespace-nowrap pb-2.5 pt-1.5 px-3 rounded-t-md! rounded-b-none! text-xs flex items-center gap-1.5 transition-colors cursor-pointer',
                  ]"
                  type="button"
                  @click="activeResourceTab = 'manualNodes'"
                >
                  <span>{{ t('profileModal.tabManualNodes') }}</span>
                  <span
                    v-if="localProfile.manualNodes?.length"
                    :class="
                      activeResourceTab === 'manualNodes' ? 'border-line-strong text-fg' : 'border-line text-fg-muted'
                    "
                    class="px-1.5 py-0.5 rounded-full font-mono text-xs leading-none border bg-transparent font-semibold"
                  >
                    {{ localProfile.manualNodes.length }}
                  </span>
                  <span
                    v-if="activeResourceTab === 'manualNodes'"
                    class="absolute inset-x-0 bottom-0 h-0.5 bg-accent"
                  ></span>
                </button>

                <button
                  :class="[
                    activeResourceTab === 'subProfiles'
                      ? 'text-fg font-semibold'
                      : 'text-fg-muted hover:text-fg font-medium',
                    'relative shrink-0 whitespace-nowrap pb-2.5 pt-1.5 px-3 rounded-t-md! rounded-b-none! text-xs flex items-center gap-1.5 transition-colors cursor-pointer',
                  ]"
                  type="button"
                  @click="activeResourceTab = 'subProfiles'"
                >
                  <span>{{ t('profileModal.tabSubProfiles') }}</span>
                  <span
                    v-if="localProfile.subProfiles?.length"
                    :class="
                      activeResourceTab === 'subProfiles' ? 'border-line-strong text-fg' : 'border-line text-fg-muted'
                    "
                    class="px-1.5 py-0.5 rounded-full font-mono text-xs leading-none border bg-transparent font-semibold"
                  >
                    {{ localProfile.subProfiles.length }}
                  </span>
                  <span
                    v-if="activeResourceTab === 'subProfiles'"
                    class="absolute inset-x-0 bottom-0 h-0.5 bg-accent"
                  ></span>
                </button>

                <button
                  :class="[
                    activeResourceTab === 'all' ? 'text-fg font-semibold' : 'text-fg-muted hover:text-fg font-medium',
                    'relative shrink-0 whitespace-nowrap pb-2.5 pt-1.5 px-3 rounded-t-md! rounded-b-none! text-xs flex items-center gap-1.5 transition-colors cursor-pointer',
                  ]"
                  type="button"
                  @click="activeResourceTab = 'all'"
                >
                  <span>{{ t('profileModal.tabAll') }}</span>
                  <span v-if="activeResourceTab === 'all'" class="absolute inset-x-0 bottom-0 h-0.5 bg-accent"></span>
                </button>
              </nav>
            </div>

            <div v-show="activeResourceTab === 'selfHosted' || activeResourceTab === 'all'">
              <SelfHostedSourceSelector
                :inbounds="agentInbounds"
                :model-value="localProfile.selfHostedSource"
                :workers="agentWorkers"
                @update:model-value="localProfile.selfHostedSource = $event"
              />
            </div>

            <div
              v-show="activeResourceTab !== 'selfHosted'"
              :class="activeResourceTab === 'all' ? 'grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6' : ''"
            >
              <div v-show="activeResourceTab === 'manualNodes' || activeResourceTab === 'all'">
                <NodeSelector
                  :active-tag-filters="activeManualNodeTagFilters"
                  :filtered-nodes="filteredManualNodes"
                  :layout="activeResourceTab === 'all' ? 'stacked' : 'split'"
                  :nodes="allManualNodes"
                  :search-term="nodeSearchTerm"
                  :selected-ids="localProfile.manualNodes || []"
                  :tags="manualNodeTags"
                  @update:search-term="nodeSearchTerm = $event"
                  @update:tag-filters="activeManualNodeTagFilters = $event"
                  @update:selected-ids="updateSelectedIds('manualNodes', $event)"
                  @toggle-selection="toggleSelection('manualNodes', $event)"
                  @select-all="handleSelectAll('manualNodes', filteredManualNodes)"
                  @deselect-all="handleDeselectAll('manualNodes', filteredManualNodes)"
                />
              </div>

              <div v-show="activeResourceTab === 'subscriptions' || activeResourceTab === 'all'">
                <SubscriptionSelector
                  :active-tag-filters="activeSubscriptionTagFilters"
                  :filtered-subscriptions="filteredSubscriptions"
                  :layout="activeResourceTab === 'all' ? 'stacked' : 'split'"
                  :search-term="subscriptionSearchTerm"
                  :selected-ids="localProfile.subscriptions || []"
                  :subscriptions="selectableSubscriptions"
                  :tags="subscriptionTags"
                  @update:search-term="subscriptionSearchTerm = $event"
                  @update:tag-filters="activeSubscriptionTagFilters = $event"
                  @update:selected-ids="updateSelectedIds('subscriptions', $event)"
                  @toggle-selection="toggleSelection('subscriptions', $event)"
                  @select-all="handleSelectAll('subscriptions', filteredSubscriptions)"
                  @deselect-all="handleDeselectAll('subscriptions', filteredSubscriptions)"
                />
              </div>

              <div v-show="activeResourceTab === 'subProfiles' || activeResourceTab === 'all'">
                <SubProfileSelector
                  :active-tag-filters="activeSubProfileTagFilters"
                  :all-profiles="storeProfiles"
                  :filtered-profiles="filteredSubProfiles"
                  :layout="activeResourceTab === 'all' ? 'stacked' : 'split'"
                  :profiles="selectableSubProfiles"
                  :search-term="subProfileSearchTerm"
                  :selected-ids="localProfile.subProfiles || []"
                  :tags="subProfileTags"
                  :target-profile-id="localProfile.id || props.profile?.id || ''"
                  @update:search-term="subProfileSearchTerm = $event"
                  @update:tag-filters="activeSubProfileTagFilters = $event"
                  @update:selected-ids="updateSelectedIds('subProfiles', $event)"
                  @toggle-selection="toggleSelection('subProfiles', $event)"
                  @select-all="handleSelectAll('subProfiles', $event)"
                  @deselect-all="handleDeselectAll('subProfiles', filteredSubProfiles)"
                />
              </div>
            </div>
          </div>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="Boolean(isSaving)"
          data-testid="profile-modal-confirm"
          type="button"
          variant="primary"
          @click="handleConfirm"
        >
          <Loader2 v-if="Boolean(isSaving)" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('actions.confirm') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
