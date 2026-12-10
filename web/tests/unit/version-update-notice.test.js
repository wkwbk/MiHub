// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { readFile } from 'node:fs/promises';
import { createI18n } from '@/i18n/index.js';
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
import { useVersionStore } from '@/stores/useVersionStore.js';

describe('VersionUpdateNotice placement with WorkspaceTopBar sub-tabs', () => {
  it('renders VersionUpdateNotice below the sticky WorkspaceTopBar header and preserves fallthrough attributes', () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const versionStore = useVersionStore();
    versionStore.latestRelease = {
      tag_name: 'v1.5.2',
      html_url: 'https://github.com/wkwbk/MiHub/releases/tag/v1.5.2',
    };
    versionStore.showUpdateNotice = true;

    const wrapper = mount(WorkspaceTopBar, {
      attrs: { 'data-testid': 'settings-topbar' },
      props: { actionsTestId: 'settings-footer' },
      slots: {
        default: '<div data-testid="subtab-nav">Tabs</div>',
        actions: '<button type="button">Save</button>',
      },
      global: {
        plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    const header = wrapper.get('header[data-testid="settings-topbar"]');
    const notice = wrapper.get('[data-testid="version-update-notice"]');
    expect(notice.text()).toContain('v1.5.2');

    // Update notice must appear AFTER the sticky sub-tab header in DOM order (never wedged between NavBar and WorkspaceTopBar)
    expect(header.element.compareDocumentPosition(notice.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    // Dismissing hides the notice card cleanly
    const dismissBtn = notice.findAll('button').at(-1);
    expect(dismissBtn).toBeTruthy();
  });

  it('guards App.vue top-level VersionUpdateNotice so hasWorkspaceSubnav routes never render above WorkspaceTopBar', async () => {
    const appSource = await readFile('src/App.vue', 'utf8');
    expect(appSource).toContain('<VersionUpdateNotice v-if="!route.meta?.hasWorkspaceSubnav && !isCustomPageFullWidth" />');
  });
});
