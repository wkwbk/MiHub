import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import UserSubscriptionLinkModal from '@/components/modals/UserSubscriptionLinkModal.vue';
import UserTokenSecurityModal from '@/components/modals/UserTokenSecurityModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import { DIALOG_STUBS } from '../helpers/stubs.js';

const { copyMock } = vi.hoisted(() => ({
  copyMock: vi.fn().mockResolvedValue(true),
}));

vi.mock('@/utils/clipboard.js', () => ({
  copyTextToClipboard: copyMock,
}));

vi.mock('@/lib/api/members.js', async () => {
  const actual = await vi.importActual('@/lib/api/members.js');
  return {
    ...actual,
    fetchMemberSubIPs: vi.fn().mockResolvedValue([]),
  };
});

describe('UserSubscriptionLinkModal & UserTokenSecurityModal', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  const sampleItem = {
    member: {
      id: 'usr-1',
      email: 'alice@example.com',
      kind: 'standard',
      enable: true,
      up: 0,
      down: 0,
      totalGB: 0,
      expiryTime: 0,
    },
    subscription: {
      planId: 'p-daily',
      token: 'tok-alice',
      status: 'active',
      passcode: 'sec99',
    },
    plan: { planId: 'p-daily', planName: '日常主力', enabled: true },
  };

  it('copies client-specific URLs directly and emits QR payloads without any modal tabs', async () => {
    const { wrapper, pinia } = mountWithPlugins(UserSubscriptionLinkModal, {
      props: {
        show: true,
        item: sampleItem,
      },
      stubs: {
        ...DIALOG_STUBS,
      },
    });

    useSettingsStore(pinia).setConfig({ profileToken: 'feed' });
    await flushPromises();

    expect(wrapper.find('[role="tablist"]').exists()).toBe(false);

    for (const target of ['auto', 'nodes', 'base64', 'clash', 'singbox', 'surge', 'loon', 'quanx']) {
      expect(wrapper.find(`[data-testid="user-client-copy-${target}"]`).exists()).toBe(true);
    }

    await wrapper.get('[data-testid="user-client-copy-clash"]').trigger('click');
    expect(copyMock).toHaveBeenLastCalledWith(`${window.location.origin}/feed/tok-alice?clash&key=sec99`);

    await wrapper.get('[data-testid="user-client-copy-singbox"]').trigger('click');
    expect(copyMock).toHaveBeenLastCalledWith(`${window.location.origin}/feed/tok-alice?singbox&key=sec99`);

    await wrapper.get('[data-testid="user-client-qr-surge"]').trigger('click');
    expect(wrapper.emitted('open-qrcode')?.[0]?.[0]).toEqual({
      title: 'alice@example.com · 日常主力 · Surge',
      url: `${window.location.origin}/feed/tok-alice?surge&key=sec99`,
    });
  });

  it('renders populated main subscription URL and security controls in standalone UserTokenSecurityModal', async () => {
    const { wrapper, pinia } = mountWithPlugins(UserTokenSecurityModal, {
      props: {
        show: true,
        item: sampleItem,
      },
      stubs: {
        ...DIALOG_STUBS,
      },
    });

    useSettingsStore(pinia).setConfig({ profileToken: 'feed' });
    await flushPromises();

    expect(wrapper.find('[role="tablist"]').exists()).toBe(false);

    const mainInput = wrapper.get('[data-testid="user-link-modal-main-url"]');
    expect(mainInput.element.value).toBe(`${window.location.origin}/feed/tok-alice?key=sec99`);
    expect(wrapper.find('[data-testid="user-link-modal-rotate-btn"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="user-link-modal-reset-usage-btn"]').exists()).toBe(true);
  });
});
