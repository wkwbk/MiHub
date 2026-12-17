import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import SystemSettings from '@/components/settings/sections/SystemSettings.vue';
import { setLocale } from '@/i18n/index.js';
import { mountWithPlugins } from '../helpers/mount.js';
import { TeleportStub } from '../helpers/stubs.js';

const { mockShowToast } = vi.hoisted(() => ({
  mockShowToast: vi.fn(),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: mockShowToast }),
}));

describe('SystemSettings External API section', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale('zh-CN');
  });

  afterEach(() => {
    document.body.innerHTML = '';
  });

  it('hides external api form body when disabled', () => {
    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: false, tokens: [] } },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    expect(wrapper.find('[data-testid="external-api-enable-switch"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="external-api-token-name-input"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="external-api-token-input"]').exists()).toBe(false);
  });

  it('renders empty name and token inputs without fake default name and aligns label row height', () => {
    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: true, tokens: [] } },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    const nameInput = wrapper.get('[data-testid="external-api-token-name-input"]');
    const tokenInput = wrapper.get('[data-testid="external-api-token-input"]');
    expect(nameInput.element.value).toBe('');
    expect(tokenInput.element.value).toBe('');
    expect(wrapper.find('[data-testid="external-api-token-status"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="external-api-token-clear-btn"]').exists()).toBe(false);

    const nameLabelRow = nameInput.element.parentElement?.querySelector('div');
    expect(nameLabelRow?.className).toContain('min-h-5');
    expect(nameLabelRow?.className).toContain('mb-1.5');
  });

  it('collapses draft entry back to empty tokens array when cleared', async () => {
    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: true, tokens: [] } },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    const nameInput = wrapper.get('[data-testid="external-api-token-name-input"]');
    await nameInput.setValue('ci-bot');
    await flushPromises();

    const emittedAfterType = wrapper.emitted('update:settings');
    expect(emittedAfterType).toBeTruthy();
    const typedSettings = emittedAfterType.at(-1)[0];
    expect(typedSettings.externalApi.tokens).toEqual([{ name: 'ci-bot', token: '' }]);

    await wrapper.setProps({ settings: typedSettings });
    await nameInput.setValue('');
    await flushPromises();

    const emittedAfterClear = wrapper.emitted('update:settings').at(-1)[0];
    expect(emittedAfterClear.externalApi.tokens).toEqual([]);
  });

  it('keeps token name empty when generating a random token', async () => {
    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: { storageType: 'sqlite', externalApi: { enabled: true, tokens: [] } },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    const genBtn = wrapper.findAll('button').find((btn) => btn.text().includes('生成随机 Token'));
    expect(genBtn).toBeTruthy();
    await genBtn.trigger('click');
    await flushPromises();

    const nextSettings = wrapper.emitted('update:settings').at(-1)[0];
    expect(nextSettings.externalApi.tokens).toHaveLength(1);
    expect(nextSettings.externalApi.tokens[0].name).toBe('');
    expect(nextSettings.externalApi.tokens[0].token).toMatch(/^[0-9a-z]+$/);
  });

  it('shows status and clear button for saved redacted token and toggles clearToken', async () => {
    const { wrapper } = mountWithPlugins(SystemSettings, {
      props: {
        settings: {
          storageType: 'sqlite',
          externalApi: {
            enabled: true,
            tokens: [{ id: 'tok_1', name: 'automation', token: '', hasToken: true, tokenPreview: 'abcd****wxyz' }],
          },
        },
        exportBackup: vi.fn(),
        handleReset: vi.fn(),
      },
      stubs: { Teleport: TeleportStub },
    });

    expect(wrapper.get('[data-testid="external-api-token-status"]').text()).toContain('已配置 · abcd****wxyz');
    const clearBtn = wrapper.get('[data-testid="external-api-token-clear-btn"]');
    await clearBtn.trigger('click');
    await flushPromises();

    const nextSettings = wrapper.emitted('update:settings').at(-1)[0];
    expect(nextSettings.externalApi.tokens).toEqual([
      {
        id: 'tok_1',
        name: 'automation',
        token: '',
        hasToken: true,
        tokenPreview: 'abcd****wxyz',
        clearToken: true,
      },
    ]);
  });
});
