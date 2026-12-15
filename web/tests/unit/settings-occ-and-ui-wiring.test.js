import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { defineComponent, nextTick, reactive } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { createI18n } from '@/i18n/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { QUERY_KEYS, bindPiniaQueryClient } from '@/lib/query-client.js';
import { useDataStore } from '@/stores/useDataStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useSettingsLogic } from '@/composables/useSettingsLogic.js';
import BasicSettings from '@/components/settings/sections/BasicSettings.vue';
import WebdavBackupSettings from '@/components/settings/sections/WebdavBackupSettings.vue';
import TwoFactorSettingsCard from '@/components/settings/sections/TwoFactorSettingsCard.vue';
import GlobalSettings from '@/components/settings/sections/GlobalSettings.vue';
import AuditLogsPanel from '@/components/log-center/AuditLogsPanel.vue';
import MySubscriptionsView from '@/views/MySubscriptionsView.vue';

const {
  mockRequest,
  mockFetchSettings,
  mockSaveSettings,
  mockResetSettings,
  mockRotateMyToken,
  mockRunWebdavBackup,
  mockListWebdavBackups,
  mockShowToast,
  mockConfirmAction,
  mockFetchAuditLogs,
} = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockFetchSettings: vi.fn(),
  mockSaveSettings: vi.fn(),
  mockResetSettings: vi.fn(),
  mockRotateMyToken: vi.fn(),
  mockRunWebdavBackup: vi.fn(),
  mockListWebdavBackups: vi.fn(),
  mockShowToast: vi.fn(),
  mockConfirmAction: vi.fn(),
  mockFetchAuditLogs: vi.fn(),
}));

const route = reactive({ query: {}, path: '/panel/subscriptions' });

vi.mock('qrcode', () => ({
  default: {
    toDataURL: vi.fn(async () => 'data:image/png;base64,MOCKQR'),
  },
}));

vi.mock('vue-router', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    useRoute: () => route,
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  };
});

vi.mock('@/lib/http.js', () => ({
  request: (...args) => mockRequest(...args),
  api: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    put: vi.fn(),
    del: vi.fn(),
  },
}));

vi.mock('@/lib/api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    fetchSettings: (...args) => mockFetchSettings(...args),
    saveSettings: (...args) => mockSaveSettings(...args),
    resetSettings: (...args) => mockResetSettings(...args),
    rotateMyToken: (...args) => mockRotateMyToken(...args),
    runWebdavBackup: (...args) => mockRunWebdavBackup(...args),
    listWebdavBackups: (...args) => mockListWebdavBackups(...args),
  };
});

vi.mock('@/lib/system-logs-api.js', () => ({
  fetchAuditLogs: (...args) => mockFetchAuditLogs(...args),
  clearAuditLogs: vi.fn(async () => ({ success: true })),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: mockShowToast }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: (...args) => mockConfirmAction(...args),
}));

vi.mock('@/composables/useBackupLogic.js', () => ({
  useBackupLogic: () => ({
    exportBackup: vi.fn(),
    importBackup: vi.fn(),
  }),
}));

vi.mock('@/components/modals/ProfileModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/CopyLinkModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/ProfileSharesModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/QRCodeModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/SubscriptionSimulateModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/LogModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/TagManagementModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/NodePreview/NodePreviewModal.vue', () => ({ default: { template: '<div />' } }));
vi.mock('@/components/modals/BatchTagModal.vue', () => ({ default: { template: '<div />' } }));

const PassThroughStub = { template: '<div><slot /></div>' };
const SelectStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template: '<div class="select-stub" :data-value="modelValue"><slot /></div>',
};
const SelectItemStub = {
  props: ['value'],
  template: '<div class="select-item-stub" :data-item-value="value"><slot /></div>',
};
const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="Boolean(disabled)" @change="!disabled && $emit(\'update:modelValue\', $event.target.checked)" />',
};

const wrappers = [];

describe('Settings OCC atomic sync and UI wiring refactors', () => {
  beforeEach(() => {
    mockRequest.mockReset();
    mockFetchSettings.mockReset();
    mockSaveSettings.mockReset();
    mockResetSettings.mockReset();
    mockRotateMyToken.mockReset();
    mockRunWebdavBackup.mockReset();
    mockListWebdavBackups.mockReset();
    mockShowToast.mockReset();
    mockConfirmAction.mockReset();
    mockConfirmAction.mockResolvedValue(true);
    mockFetchAuditLogs.mockReset();
    route.query = {};
    route.path = '/panel/subscriptions';
  });

  afterEach(() => {
    while (wrappers.length > 0) {
      wrappers.pop()?.unmount();
    }
    document.body.innerHTML = '';
  });

  it('syncPersistedSettings updates baseline configVersion, preserves unsaved edits, and syncs store/cache', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    bindPiniaQueryClient(pinia, qc);

    const serverSettings = {
      ...structuredClone(DEFAULT_SETTINGS),
      configVersion: 7,
      fileName: 'SavedName',
      myToken: 'old-token',
      tokenAutoRotate: { enabled: true, intervalDays: 3, lastRotatedAt: null },
      webdavBackup: { ...DEFAULT_SETTINGS.webdavBackup, enabled: true, retentionCount: 5 },
    };
    mockFetchSettings.mockResolvedValue({ success: true, data: serverSettings });
    mockSaveSettings.mockResolvedValue({
      success: true,
      data: { ...serverSettings, configVersion: 10, webdavBackup: { ...serverSettings.webdavBackup, retentionCount: 12 } },
    });

    const Host = defineComponent({
      setup() {
        return useSettingsLogic();
      },
      template: '<div />',
    });
    const wrapper = mount(Host, {
      global: { plugins: [pinia, createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient: qc }]] },
    });
    wrappers.push(wrapper);

    await wrapper.vm.loadSettings({ force: true });
    expect(wrapper.vm.hasChanges).toBe(false);
    expect(wrapper.vm.settings.configVersion).toBe(7);

    // Server-side token rotation: keeps hasChanges clean and bumps configVersion + store/cache
    wrapper.vm.syncPersistedSettings({
      myToken: 'rotated-token',
      tokenAutoRotate: { lastRotatedAt: '2026-12-15T10:00:00Z' },
      configVersion: 8,
    });
    await nextTick();

    expect(wrapper.vm.hasChanges).toBe(false);
    expect(wrapper.vm.settings.configVersion).toBe(8);
    expect(wrapper.vm.settings.myToken).toBe('rotated-token');
    expect(wrapper.vm.settings.tokenAutoRotate).toEqual({
      enabled: true,
      intervalDays: 3,
      lastRotatedAt: '2026-12-15T10:00:00Z',
    });
    expect(useSettingsStore().config.configVersion).toBe(8);
    expect(qc.getQueryData(QUERY_KEYS.settings)).toMatchObject({
      configVersion: 8,
      myToken: 'rotated-token',
    });

    // Unsaved edit before independent server backup stays dirty and keeps unsaved value
    wrapper.vm.settings.webdavBackup = { ...wrapper.vm.settings.webdavBackup, retentionCount: 12 };
    await nextTick();
    expect(wrapper.vm.hasChanges).toBe(true);

    wrapper.vm.syncPersistedSettings({
      webdavBackup: {
        lastBackupAt: '2026-12-15T11:00:00Z',
        lastBackupStatus: 'success',
        lastBackupMessage: 'done',
        lastBackupFile: 'bak.json',
      },
      configVersion: 9,
    });
    await nextTick();

    expect(wrapper.vm.hasChanges).toBe(true);
    expect(wrapper.vm.settings.configVersion).toBe(9);
    expect(wrapper.vm.settings.webdavBackup.retentionCount).toBe(12);
    expect(wrapper.vm.settings.webdavBackup.lastBackupFile).toBe('bak.json');

    await wrapper.vm.handleSave();
    expect(mockSaveSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        configVersion: 9,
        webdavBackup: expect.objectContaining({ retentionCount: 12 }),
      }),
    );
  });

  it('BasicSettings, WebdavBackupSettings, and TwoFactorSettingsCard propagate configVersion via inject without dirtying Settings', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    bindPiniaQueryClient(pinia, qc);

    const serverSettings = {
      ...structuredClone(DEFAULT_SETTINGS),
      configVersion: 3,
      myToken: 'tok-v3',
      webdavBackup: { ...DEFAULT_SETTINGS.webdavBackup, enabled: true, endpoint: 'https://dav.example.com' },
    };
    mockFetchSettings.mockResolvedValue({ success: true, data: serverSettings });
    mockRotateMyToken.mockResolvedValue({
      success: true,
      data: { myToken: 'tok-v4', rotatedAt: '2026-12-15T12:00:00Z', notified: false, configVersion: 4 },
    });
    mockRunWebdavBackup.mockResolvedValue({
      success: true,
      timestamp: '2026-12-15T12:05:00Z',
      file: 'bak-v5.json',
      message: 'OK',
      configVersion: 5,
    });
    mockRequest.mockImplementation(async (url) => {
      if (url === '/api/auth/2fa/status') {
        return { success: true, enabled: false, recoveryCodesRemaining: 0 };
      }
      if (url === '/api/auth/2fa/setup') {
        return {
          success: true,
          secret: 'JBSWY3DPEHPK3PXP',
          otpauthUri: 'otpauth://totp/MiHub?secret=JBSWY3DPEHPK3PXP',
          configVersion: 6,
        };
      }
      if (url === '/api/auth/2fa/enable') {
        return { success: true, enabled: true, recoveryCodes: ['ABCD-1234'], configVersion: 7 };
      }
      return { success: true };
    });

    const Host = defineComponent({
      components: { BasicSettings, WebdavBackupSettings, TwoFactorSettingsCard },
      setup() {
        return useSettingsLogic();
      },
      template: `
        <div>
          <BasicSettings :settings="settings" :disguise-config="disguiseConfig" @update:settings="settings = $event" @update:disguise-config="disguiseConfig = $event" />
          <WebdavBackupSettings :settings="settings" @update:settings="settings = $event" />
          <TwoFactorSettingsCard />
        </div>
      `,
    });

    const wrapper = mount(Host, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' }), [VueQueryPlugin, { queryClient: qc }]],
        stubs: { Select: SelectStub, SelectTrigger: PassThroughStub, SelectValue: PassThroughStub, SelectContent: PassThroughStub, SelectItem: SelectItemStub, Switch: SwitchStub, SettingHelpTip: true },
      },
    });
    wrappers.push(wrapper);

    await wrapper.vm.loadSettings({ force: true });
    await flushPromises();
    expect(wrapper.vm.hasChanges).toBe(false);

    // 1. Rotate token
    await wrapper.get('[data-testid="rotate-mytoken-now-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.myToken).toBe('tok-v4');
    expect(wrapper.vm.settings.configVersion).toBe(4);
    expect(wrapper.vm.hasChanges).toBe(false);

    // 2. WebDAV backup
    const runBackupBtn = wrapper.findAll('button').find((b) => b.text().trim() === '立即备份');
    await runBackupBtn.trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.webdavBackup.lastBackupFile).toBe('bak-v5.json');
    expect(wrapper.vm.settings.configVersion).toBe(5);
    expect(wrapper.vm.hasChanges).toBe(false);

    // 3. 2FA setup & enable
    const enable2faBtn = wrapper.findAll('button').find((b) => b.text().trim() === '开启两步验证');
    await enable2faBtn.trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.configVersion).toBe(6);

    const codeInput = wrapper.find('input[placeholder="123456"]');
    await codeInput.setValue('123456');
    const confirmEnableBtn = wrapper.findAll('button').find((b) => b.text().trim() === '确认并启用');
    await confirmEnableBtn.trigger('click');
    await flushPromises();
    expect(wrapper.vm.settings.configVersion).toBe(7);
    expect(wrapper.vm.hasChanges).toBe(false);
  });

  it('AuditLogsPanel exposes profile_shares, profile_members, and members filter categories', async () => {
    mockFetchAuditLogs.mockResolvedValue({
      success: true,
      total: 3,
      entries: [
        { id: '1', category: 'profile_shares', action: 'share.create', actor: 'admin', status: 'success', timestamp: 1700000001000 },
        { id: '2', category: 'profile_members', action: 'profile_member.add', actor: 'admin', status: 'success', timestamp: 1700000002000 },
        { id: '3', category: 'members', action: 'member.kick', actor: 'admin', status: 'success', timestamp: 1700000003000 },
      ],
    });

    const wrapper = mount(AuditLogsPanel, {
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
        },
      },
    });
    wrappers.push(wrapper);
    await flushPromises();

    const categoryValues = wrapper.findAll('.select-item-stub').map((el) => el.attributes('data-item-value'));
    expect(categoryValues).toContain('profile_shares');
    expect(categoryValues).toContain('profile_members');
    expect(categoryValues).toContain('members');

    const selects = wrapper.findAllComponents(SelectStub);
    await selects[0].vm.$emit('update:modelValue', 'profile_members');
    await nextTick();

    const rows = wrapper.findAll('[data-testid="audit-log-row"]');
    expect(rows).toHaveLength(1);
    expect(rows[0].text()).toContain('profile_member.add');
  });

  it('GlobalSettings renders and updates defaultPrefixSettings.prependTagName', async () => {
    let model = {
      ...structuredClone(DEFAULT_SETTINGS),
      defaultPrefixSettings: {
        ...DEFAULT_SETTINGS.defaultPrefixSettings,
        prependTagName: false,
      },
    };
    const wrapper = mount(GlobalSettings, {
      props: {
        settings: model,
        'onUpdate:settings': (next) => {
          model = next;
          wrapper.setProps({ settings: next });
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          OperatorChain: true,
        },
      },
    });
    wrappers.push(wrapper);

    expect(wrapper.text()).toContain('订阅标签名附加前缀开关');
    const selects = wrapper.findAllComponents(SelectStub);
    expect(selects.length).toBeGreaterThanOrEqual(4);
    await selects[2].vm.$emit('update:modelValue', 'true');
    await nextTick();
    expect(model.defaultPrefixSettings.prependTagName).toBe(true);
  });

  it('MySubscriptionsView ?focus=<profileId> clears filters, switches page, highlights ProfileCard, and scrolls', async () => {
    const scrollSpy = vi.fn();
    Element.prototype.scrollIntoView = scrollSpy;
    localStorage.setItem('profilesPPS', '6');

    const pinia = createPinia();
    setActivePinia(pinia);
    const dataStore = useDataStore();
    dataStore.profiles = Array.from({ length: 10 }, (_, idx) => ({
      id: `prof-${idx + 1}`,
      name: `Profile ${idx + 1}`,
      enabled: true,
      isPublic: true,
      downloadCount: 0,
      subscriptions: [],
      manualNodes: [],
      subProfiles: [],
      tags: idx === 8 ? ['VIP'] : ['General'],
    }));

    route.query = { tab: 'profiles', focus: 'prof-9' };

    const wrapper = mount(MySubscriptionsView, {
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    wrappers.push(wrapper);

    await flushPromises();
    await nextTick();
    await flushPromises();

    // prof-9 is item #9 (page 2 when profilesPerPage=6)
    const targetCard = wrapper.find('[data-profile-id="prof-9"]');
    expect(targetCard.exists()).toBe(true);
    expect(targetCard.classes()).toContain('ring-2');
    expect(scrollSpy).toHaveBeenCalled();

    // Filter blocking test: apply search filter excluding prof-2, then focus prof-2
    const searchInput = wrapper.get('[data-testid="profile-search"]');
    await searchInput.setValue('Profile 9');
    await nextTick();
    expect(wrapper.find('[data-profile-id="prof-2"]').exists()).toBe(false);

    route.query = { tab: 'profiles', focus: 'prof-2' };
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wrapper.find('[data-profile-id="prof-2"]').exists()).toBe(true);
    expect(wrapper.find('[data-profile-id="prof-2"]').classes()).toContain('ring-2');
    localStorage.removeItem('profilesPPS');
  });
});
