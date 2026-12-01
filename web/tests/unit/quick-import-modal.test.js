import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import QuickImportModal from '@/components/modals/QuickImportModal.vue';
import { createI18n } from '@/i18n/index.js';

const globalOptions = () => ({
  plugins: [createI18n({ initialLocale: 'en-US' })],
  stubs: {
    Teleport: true,
  },
});

describe('QuickImportModal', () => {
  beforeEach(() => {
    window.history.replaceState({}, '', '/public');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('renders through native Dialog and emits close on close button click', async () => {
    const wrapper = mount(QuickImportModal, {
      props: {
        show: true,
        profile: { id: 'p1', name: 'Demo' },
        clients: [],
        profileToken: 'profiles',
      },
      global: globalOptions(),
    });

    expect(wrapper.find('[role="dialog"]').exists()).toBe(true);
    expect(wrapper.text()).toContain('Choose client import');
    await wrapper.find('button[aria-label="Close"]').trigger('click');

    expect(wrapper.emitted('close')).toBeTruthy();
  });

  it('uses mihomo deep link and an explicit Clash target for Clash-Party one-click import', async () => {
    const mockLocation = {
      href: 'https://mihub.example/public',
      origin: 'https://mihub.example',
    };
    vi.stubGlobal('location', mockLocation);

    const wrapper = mount(QuickImportModal, {
      props: {
        show: true,
        profile: { id: 'p1', customId: '!luckyss', name: 'Lucky SS' },
        clients: [{ id: 'clash-party', name: 'Clash Party', platforms: ['windows'] }],
        profileToken: '',
      },
      global: globalOptions(),
    });

    await wrapper.find('button.group').trigger('click');

    const expectedUrl = encodeURIComponent('https://mihub.example/sub/!luckyss?target=clash');
    expect(mockLocation.href).toBe(`mihomo://install-config?url=${expectedUrl}&name=Lucky%20SS`);
  });
});
