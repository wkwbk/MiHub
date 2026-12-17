import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import PanelTlsSettingsCard from '@/components/settings/sections/PanelTlsSettingsCard.vue';
import { Select } from '@/components/ui/select/index.js';
import { createI18n } from '@/i18n/index.js';

const { requestMock, showToastMock } = vi.hoisted(() => ({
  requestMock: vi.fn(),
  showToastMock: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: requestMock,
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: showToastMock }),
}));

function mountCard(locale = 'en-US') {
  return mount(PanelTlsSettingsCard, {
    attachTo: document.body,
    global: {
      plugins: [createPinia(), createI18n({ initialLocale: locale })],
      stubs: {
        Teleport: true,
      },
    },
  });
}

describe('PanelTlsSettingsCard.vue', () => {
  beforeEach(() => {
    requestMock.mockReset();
    showToastMock.mockReset();
    document.body.innerHTML = '';
  });

  it('renders cleanly in zh-CN and en-US without leaking i18n keys', async () => {
    requestMock.mockResolvedValue({
      success: true,
      tls: {
        enabled: false,
        active: false,
        source: 'none',
        managedByEnv: false,
        disabledByEnv: false,
        desktopMode: false,
        listenAddr: '0.0.0.0:18080',
        certFile: '',
        keyFile: '',
        restartRequired: false,
      },
    });

    const enWrapper = mountCard('en-US');
    await flushPromises();
    expect(enWrapper.text()).toContain('Panel HTTPS & custom certificates');
    expect(enWrapper.find('[data-testid="panel-tls-enable-switch"]').exists()).toBe(true);
    expect(enWrapper.find('[data-testid="panel-tls-cert-input"]').exists()).toBe(false);
    expect(enWrapper.text()).not.toMatch(/[\u4e00-\u9fff]/);
    expect(enWrapper.text()).not.toContain('systemSettings.');
    enWrapper.unmount();

    const zhWrapper = mountCard('zh-CN');
    await flushPromises();
    expect(zhWrapper.text()).toContain('面板 HTTPS 与自定义证书');
    expect(zhWrapper.find('[data-testid="panel-tls-enable-switch"]').exists()).toBe(true);
    expect(zhWrapper.find('[data-testid="panel-tls-cert-input"]').exists()).toBe(false);
    zhWrapper.unmount();
  });

  it('verifies cert paths, saves TLS settings, and triggers graceful restart', async () => {
    requestMock.mockImplementation(async (url, opts) => {
      if (url === '/api/system/tls' && (!opts || !opts.method || opts.method === 'GET')) {
        return {
          success: true,
          tls: {
            enabled: false,
            active: false,
            source: 'none',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '',
            keyFile: '',
            restartRequired: false,
          },
        };
      }
      if (url === '/api/system/tls/test') {
        return {
          success: true,
          certInfo: {
            subject: 'panel.example.com',
            issuer: "Let's Encrypt",
            dnsNames: ['panel.example.com'],
            notBefore: '2026-12-01T00:00:00Z',
            notAfter: '2027-03-01T00:00:00Z',
            daysLeft: 88,
            fingerprintSha256: 'AA:BB:CC',
          },
        };
      }
      if (url === '/api/system/tls' && opts?.method === 'PUT') {
        return {
          success: true,
          appliedImmediately: false,
          restartRequired: true,
          message: 'Saved, restart required',
          tls: {
            enabled: true,
            active: false,
            source: 'db',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '/certs/fullchain.pem',
            keyFile: '/certs/privkey.pem',
            restartRequired: true,
          },
        };
      }
      if (url === '/api/system/restart') {
        return {
          success: true,
          restarting: true,
          nextScheme: 'https',
          tlsEnabled: true,
          message: 'Restarting gracefully',
        };
      }
      return { success: true };
    });

    const wrapper = mountCard('en-US');
    await flushPromises();

    await wrapper.get('[data-testid="panel-tls-enable-switch"]').trigger('click');
    await wrapper.get('[data-testid="panel-tls-cert-input"]').setValue('/certs/fullchain.pem');
    await wrapper.get('[data-testid="panel-tls-key-input"]').setValue('/certs/privkey.pem');

    await wrapper.get('[data-testid="panel-tls-verify-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.get('[data-testid="panel-tls-cert-info"]').text()).toContain('panel.example.com');
    expect(wrapper.get('[data-testid="panel-tls-cert-info"]').text()).toContain('88 days left');

    await wrapper.get('[data-testid="panel-tls-save-btn"]').trigger('click');
    await flushPromises();
    expect(wrapper.find('[data-testid="panel-tls-restart-notice"]').exists()).toBe(true);
    expect(wrapper.get('[data-testid="panel-tls-restart-btn"]').text()).toContain('Restart to apply');

    await wrapper.get('[data-testid="panel-tls-restart-btn"]').trigger('click');
    await flushPromises();
    const confirmBtn = document.body.querySelector('[data-testid="panel-tls-restart-confirm-btn"]');
    expect(confirmBtn).not.toBeNull();
    confirmBtn.click();
    await flushPromises();

    expect(requestMock).toHaveBeenCalledWith('/api/system/restart', { method: 'POST', body: '{}' });
    expect(wrapper.find('[data-testid="panel-tls-redirect-banner"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('locks form inputs in env-managed mode and hides restart in desktop mode', async () => {
    requestMock.mockResolvedValueOnce({
      success: true,
      tls: {
        enabled: true,
        active: true,
        source: 'env',
        managedByEnv: true,
        disabledByEnv: false,
        desktopMode: false,
        listenAddr: '0.0.0.0:18080',
        certFile: '/env/cert.pem',
        keyFile: '/env/key.pem',
        restartRequired: false,
      },
    });

    const envWrapper = mountCard('en-US');
    await flushPromises();
    expect(envWrapper.find('[data-testid="panel-tls-env-notice"]').exists()).toBe(true);
    expect(envWrapper.find('[data-testid="panel-tls-save-btn"]').exists()).toBe(false);
    expect(envWrapper.find('[data-testid="panel-tls-reload-btn"]').exists()).toBe(true);
    expect(envWrapper.find('[data-testid="panel-tls-cert-input"]').exists()).toBe(false);
    expect(envWrapper.text()).toContain('/env/cert.pem');
    envWrapper.unmount();

    requestMock.mockResolvedValueOnce({
      success: true,
      tls: {
        enabled: false,
        active: false,
        source: 'desktop',
        managedByEnv: false,
        disabledByEnv: false,
        desktopMode: true,
        listenAddr: '127.0.0.1:45678',
        certFile: '',
        keyFile: '',
        restartRequired: false,
      },
    });

    const desktopWrapper = mountCard('en-US');
    await flushPromises();
    expect(desktopWrapper.find('section').exists()).toBe(false);
    desktopWrapper.unmount();
  });

  it('selects Master managed cert and submits managedCertDomain', async () => {
    requestMock.mockImplementation(async (url, opts) => {
      if (url === '/api/system/tls' && (!opts || opts.method !== 'PUT')) {
        return {
          success: true,
          tls: {
            enabled: false,
            active: false,
            source: 'none',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '',
            keyFile: '',
            restartRequired: false,
          },
          managedCerts: [
            {
              domain: 'panel.example.com',
              daysLeft: 80,
              certFile: '/data/certs/panel.example.com/fullchain.pem',
              keyFile: '/data/certs/panel.example.com/privkey.pem',
            },
          ],
        };
      }
      if (url === '/api/system/tls/test') {
        return {
          success: true,
          certInfo: {
            subject: 'panel.example.com',
            issuer: 'ZeroSSL',
            notBefore: '2026-01-01T00:00:00Z',
            notAfter: '2026-04-01T00:00:00Z',
            daysLeft: 80,
            fingerprintSha256: 'AA:BB',
          },
        };
      }
      if (url === '/api/system/tls' && opts?.method === 'PUT') {
        return {
          success: true,
          restartRequired: true,
          tls: {
            enabled: true,
            active: false,
            source: 'db',
            managedByEnv: false,
            disabledByEnv: false,
            desktopMode: false,
            listenAddr: '0.0.0.0:18080',
            certFile: '/data/certs/panel.example.com/fullchain.pem',
            keyFile: '/data/certs/panel.example.com/privkey.pem',
            restartRequired: true,
          },
        };
      }
      return { success: true };
    });

    const wrapper = mountCard('zh-CN');
    await flushPromises();

    await wrapper.get('[data-testid="panel-tls-enable-switch"]').trigger('click');
    await flushPromises();

    const selectComp = wrapper
      .findAllComponents(Select)
      .find((s) => s.find('[data-testid="panel-tls-managed-cert-select"]').exists());
    await selectComp.vm.$emit('update:modelValue', 'panel.example.com');
    await flushPromises();

    expect(wrapper.get('[data-testid="panel-tls-cert-input"]').element.value).toBe(
      '/data/certs/panel.example.com/fullchain.pem',
    );

    await wrapper.get('[data-testid="panel-tls-verify-btn"]').trigger('click');
    await flushPromises();
    const testCall = requestMock.mock.calls.find(([u]) => u === '/api/system/tls/test');
    expect(JSON.parse(testCall[1].body).managedCertDomain).toBe('panel.example.com');

    await wrapper.get('[data-testid="panel-tls-save-btn"]').trigger('click');
    await flushPromises();
    const saveCall = requestMock.mock.calls.find(([u, o]) => u === '/api/system/tls' && o?.method === 'PUT');
    expect(JSON.parse(saveCall[1].body)).toEqual({
      enabled: true,
      certFile: '/data/certs/panel.example.com/fullchain.pem',
      keyFile: '/data/certs/panel.example.com/privkey.pem',
      managedCertDomain: 'panel.example.com',
    });
    wrapper.unmount();
  });
});
