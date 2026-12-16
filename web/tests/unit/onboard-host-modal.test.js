import { describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import OnboardHostModal from '@/components/agents/modals/OnboardHostModal.vue';

describe('OnboardHostModal', () => {
  it('renders one-click install command aligned with mihub-worker.sh and auto-fills workerToken', async () => {
    const wrapper = mount(OnboardHostModal, {
      attachTo: document.body,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'deadbeef0123456789abcdef01234567',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const pre = wrapper.get('pre').text();
    expect(pre).toContain(
      'curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh | sudo bash -s --',
    );
    expect(pre).toContain('--master "https://panel.example.com"');
    expect(pre).toContain('--token "deadbeef0123456789abcdef01234567"');
    expect(pre).not.toContain('--region');

    await wrapper.get('input[placeholder="可选，如 JP-Tokyo-01"]').setValue('HK-Edge-01');
    await wrapper.get('input[placeholder="如 JP / SG / US"]').setValue('HK');
    await wrapper.get('input[placeholder="留空按服务器名生成"]').setValue('hk-01');
    await wrapper.get('input[placeholder="留空自动探测公网 IP"]').setValue('203.0.113.10');
    await wrapper.get('button[role="switch"]').trigger('click');
    await flushPromises();

    const updatedPre = wrapper.get('pre').text();
    expect(updatedPre).toContain('--name "HK-Edge-01"');
    expect(updatedPre).toContain('--region "HK"');
    expect(updatedPre).toContain('--id "hk-01"');
    expect(updatedPre).toContain('--public-host "203.0.113.10"');
    expect(updatedPre).toContain('--with-singbox');

    wrapper.unmount();
    document.body.innerHTML = '';
  });

  it('does not leak global workerToken into install command when editing a dial worker with custom token', async () => {
    const wrapper = mount(OnboardHostModal, {
      attachTo: document.body,
      props: {
        show: true,
        endpoint: 'https://panel.example.com',
        hasToken: true,
        tempToken: 'global-token-should-not-be-used',
        editingWorker: {
          id: 'dial-c12fa7ed',
          name: 'CUSB',
          region: 'US',
          publicHost: 'no.cusb.ijg.cc',
          connectionMode: 'dial',
          dialEndpoint: 'wss://no.cusb.ijg.cc:18443/ws/0ac1c5e81e51b39e',
          dialInsecureTls: true,
          hasToken: true,
          cores: { 'sing-box': { installed: true, running: false } },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Teleport: true,
        },
      },
    });
    await flushPromises();

    const pre = wrapper.get('pre').text();
    expect(pre).toContain('--token "<CURRENT_NODE_TOKEN>"');
    expect(pre).not.toContain('global-token-should-not-be-used');
    expect(wrapper.text()).toContain('当前节点使用独立密钥');

    await wrapper.get('input[placeholder="留空保持当前密钥不变"]').setValue('new-node-token-123');
    await flushPromises();

    const updatedPre = wrapper.get('pre').text();
    expect(updatedPre).toContain('--token "new-node-token-123"');
    expect(wrapper.text()).not.toContain('当前节点使用独立密钥');

    wrapper.unmount();
    document.body.innerHTML = '';
  });
});
