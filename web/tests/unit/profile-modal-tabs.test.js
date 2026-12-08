// @vitest-environment happy-dom
import { computed, nextTick } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import ProfileModal from '@/components/modals/ProfileModal.vue';
import { createI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';

vi.mock('@/composables/useManualNodes.js', () => ({
  useManualNodes: () => ({ manualNodeGroups: computed(() => []) }),
}));

const activateTab = async (tabButton) => {
  await tabButton.trigger('mousedown', { button: 0, ctrlKey: false });
  await tabButton.trigger('click');
  await flushPromises();
  await nextTick();
};

const isVisibleSection = (sectionWrapper) => {
  return sectionWrapper.attributes('style') !== 'display: none;';
};

describe('ProfileModal 4-tab editor', () => {
  let wrapper = null;
  let pinia = null;

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  function mountModal(propsOverride = {}) {
    wrapper = mount(ProfileModal, {
      props: {
        show: true,
        isNew: false,
        profile: {
          id: 'prof-1',
          name: 'Main Profile',
          linkId: 'main-prof',
          manualNodes: ['n1'],
          subscriptions: ['s1'],
          subProfiles: [],
          enabled: true,
        },
        allManualNodes: [
          {
            id: 'n1',
            name: 'Node 1',
            url: 'ss://YWVzLTEyOC1nY206cGFzc0AxLjIuMy40OjQ0Mw==#Node1',
            enabled: true,
          },
        ],
        allSubscriptions: [{ id: 's1', name: 'Sub 1', url: 'https://example.com/sub', enabled: true }],
        ...propsOverride,
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' }), pinia],
        stubs: {
          Teleport: true,
          TransformSchemeEditor: true,
          OperatorChain: true,
          DatePicker: true,
          TagInput: true,
          Draggable: true,
          ConfirmPopover: {
            template: '<div><slot name="trigger" :toggle="() => {}" /></div>',
          },
        },
      },
    });
    return wrapper;
  }

  it('switches across all 4 top-level tabs and shows selected resources count', async () => {
    mountModal();
    await flushPromises();

    const basicTab = wrapper.get('[data-testid="profile-tab-basic"]');
    const resourcesTab = wrapper.get('[data-testid="profile-tab-resources"]');
    const transformTab = wrapper.get('[data-testid="profile-tab-transform"]');
    const extensionsTab = wrapper.get('[data-testid="profile-tab-extensions"]');

    const basicSection = wrapper.get('[data-testid="profile-section-basic"]');
    const resourcesSection = wrapper.get('[data-testid="profile-section-resources"]');
    const transformSection = wrapper.get('[data-testid="profile-section-transform"]');
    const extensionsSection = wrapper.get('[data-testid="profile-section-extensions"]');

    expect(basicTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(basicSection)).toBe(true);
    expect(isVisibleSection(resourcesSection)).toBe(false);
    expect(isVisibleSection(transformSection)).toBe(false);
    expect(isVisibleSection(extensionsSection)).toBe(false);
    expect(wrapper.get('[data-testid="profile-tab-resources-count"]').text()).toBe('2');

    await activateTab(resourcesTab);
    expect(resourcesTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(basicSection)).toBe(false);
    expect(isVisibleSection(resourcesSection)).toBe(true);
    expect(isVisibleSection(transformSection)).toBe(false);
    expect(isVisibleSection(extensionsSection)).toBe(false);

    await activateTab(transformTab);
    expect(transformTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(transformSection)).toBe(true);
    expect(isVisibleSection(resourcesSection)).toBe(false);

    await activateTab(extensionsTab);
    expect(extensionsTab.attributes('data-state')).toBe('active');
    expect(isVisibleSection(extensionsSection)).toBe(true);
    expect(isVisibleSection(transformSection)).toBe(false);
  });

  it('shows override indicators only when transform or extension overrides are set', async () => {
    mountModal();
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-transform-indicator"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="profile-tab-extensions-indicator"]').exists()).toBe(false);

    await wrapper.setProps({
      profile: {
        id: 'prof-2',
        name: 'Customized Profile',
        linkId: 'custom-prof',
        transformMode: 'smart',
        portalMode: 'portal',
        manualNodes: [],
        subscriptions: [],
        subProfiles: [],
      },
    });
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-transform-indicator"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="profile-tab-extensions-indicator"]').exists()).toBe(true);
  });

  it('switches to basic tab when confirming with empty name from another tab', async () => {
    mountModal({
      profile: {
        id: 'prof-empty',
        name: '',
        linkId: 'valid-id',
        manualNodes: [],
        subscriptions: [],
        subProfiles: [],
      },
    });
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-resources"]'));
    expect(wrapper.get('[data-testid="profile-tab-resources"]').attributes('data-state')).toBe('active');

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toHaveLength(1);
  });

  it('switches to extensions tab, shows error toast, and blocks save on invalid portal URL or port', async () => {
    mountModal();
    await flushPromises();

    const toastStore = useToastStore(pinia);
    const toastSpy = vi.spyOn(toastStore, 'showToast');

    await activateTab(wrapper.get('[data-testid="profile-tab-extensions"]'));
    await wrapper.get('#profile-portal-redirect-url').setValue('ftp://invalid-scheme.example');
    await flushPromises();

    expect(wrapper.find('[data-testid="profile-tab-extensions-error"]').exists()).toBe(true);

    await activateTab(wrapper.get('[data-testid="profile-tab-basic"]'));
    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');

    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toBeUndefined();
    expect(toastSpy).toHaveBeenCalledWith('请输入有效的 http:// 或 https:// 网址', 'error');

    await wrapper.get('#profile-portal-redirect-url').setValue('https://example.com');
    await wrapper.get('#profile-multisocks-start-port').setValue('80');
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-basic"]'));
    await wrapper.get('[data-testid="profile-modal-confirm"]').trigger('click');
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');
    expect(wrapper.emitted('save')).toBeUndefined();
    expect(toastSpy).toHaveBeenCalledWith('端口必须为 1024 到 60000 之间的整数', 'error');
  });

  it('resets active tab back to basic when reopened', async () => {
    mountModal();
    await flushPromises();

    await activateTab(wrapper.get('[data-testid="profile-tab-extensions"]'));
    expect(wrapper.get('[data-testid="profile-tab-extensions"]').attributes('data-state')).toBe('active');

    await wrapper.setProps({ show: false });
    await flushPromises();
    await wrapper.setProps({ show: true });
    await flushPromises();

    expect(wrapper.get('[data-testid="profile-tab-basic"]').attributes('data-state')).toBe('active');
  });
});
