import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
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
    vi.restoreAllMocks();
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
        profile: { id: 'p1', linkId: '!luckyss', name: 'Lucky SS' },
        clients: [{ id: 'clash-party', name: 'Clash Party', platforms: ['windows'] }],
        profileToken: '',
      },
      global: globalOptions(),
    });

    await wrapper.find('button.group').trigger('click');

    const expectedUrl = encodeURIComponent('https://mihub.example/sub/!luckyss?target=clash');
    expect(mockLocation.href).toBe(`mihomo://install-config?url=${expectedUrl}&name=Lucky%20SS`);
  });

  it('renders client tiles in a hairline grid with concentric centered icons and solid Badge', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Windows NT 10.0; Win64; x64)');

    const wrapper = mount(QuickImportModal, {
      props: {
        show: true,
        profile: { id: 'p1', name: 'Demo' },
        clients: [
          {
            id: 'v2rayn',
            name: 'v2rayN',
            icon: '/icons/clients/v2rayn.webp',
            platforms: ['windows', 'linux'],
          },
        ],
        profileToken: 'profiles',
      },
      global: globalOptions(),
    });

    await nextTick();

    const tile = wrapper.find('button.group');
    expect(tile.exists()).toBe(true);
    expect(tile.classes()).toContain('rounded-none');
    expect(tile.classes()).toContain('pt-9');

    const badge = tile.find('[data-slot="badge"]');
    expect(badge.exists()).toBe(true);
    expect(badge.attributes('data-variant')).toBe('solid');
    expect(badge.find('.bg-emerald-500').exists()).toBe(false);

    expect(tile.find('div.size-12').exists()).toBe(false);

    const img = tile.find('img');
    expect(img.exists()).toBe(true);
    expect(img.classes()).toContain('size-11');
    expect(img.classes()).toContain('rounded-md');
    expect(img.classes()).toContain('object-contain');
    expect(img.classes()).toContain('object-center');
    expect(img.classes()).not.toContain('object-cover');
    expect(img.classes()).not.toContain('p-1');
  });
});
