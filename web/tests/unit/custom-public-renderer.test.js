import { beforeEach, describe, expect, it, vi } from 'vitest';
import { mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import CustomPublicRenderer from '@/components/public/CustomPublicRenderer.vue';

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/public' }),
}));

const mountRenderer = (options) =>
  mount(CustomPublicRenderer, {
    ...options,
    global: {
      plugins: [createPinia()],
      ...options.global,
    },
  });

describe('CustomPublicRenderer', () => {
  beforeEach(() => {
    vi.spyOn(console, 'warn').mockImplementation((message) => {
      if (String(message).includes('Teleport target')) return;
      return undefined;
    });
  });
  it('sanitizes inline custom HTML before v-html rendering', () => {
    const wrapper = mountRenderer({
      props: {
        content:
          '<div onclick="alert(1)">Hello <img src=x onerror="alert(2)"></div><script>alert(3)</script>{{ profiles }}',
        css: '',
        config: { customPage: { type: 'html' } },
      },
    });

    const containerHtml = wrapper.find('.custom-html-container').html();
    expect(containerHtml).toContain('Hello');
    expect(containerHtml).toContain('data-slot="profiles"');
    expect(containerHtml).not.toContain('onclick');
    expect(containerHtml).not.toContain('onerror');
    expect(containerHtml).not.toContain('<script');
  });

  it('does not execute custom page scripts in inline HTML', async () => {
    const appendSpy = vi.spyOn(document.body, 'appendChild');
    mountRenderer({
      props: {
        content: '<div>Hello</div><script>window.__mihub_xss = true</script>',
        css: '',
        config: { customPage: { type: 'html' } },
      },
    });
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(appendSpy).not.toHaveBeenCalledWith(expect.objectContaining({ tagName: 'SCRIPT' }));
    expect(window.__mihub_xss).toBeUndefined();
  });

  it('does not crash Teleport when user prose mentions data-slot="profiles" without a real slot element', async () => {
    const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const wrapper = mountRenderer({
      props: {
        content: '<p>Example snippet: &lt;div data-slot="profiles"&gt;&lt;/div&gt;</p>',
        css: '.box { color: red; }',
        config: { customPage: { type: 'html' } },
      },
      slots: {
        profiles: '<div class="real-profiles-slot">Profiles</div>',
      },
    });
    await new Promise((resolve) => setTimeout(resolve, 10));

    expect(wrapper.find('.real-profiles-slot').exists()).toBe(false);
    expect(warnSpy).not.toHaveBeenCalled();
    const injectedStyle = document.getElementById('custom-public-page-styles');
    expect(injectedStyle?.textContent).toContain('@scope (.custom-public-renderer)');
  });
});
