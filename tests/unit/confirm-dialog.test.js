// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import ConfirmDialog from '@/components/ui/ConfirmDialog.vue';
import { confirmAction } from '@/composables/useConfirm.js';

describe('ConfirmDialog chained confirmations', () => {
  it('does not auto-cancel a second confirmAction triggered immediately after the first confirms', async () => {
    const wrapper = mount(ConfirmDialog, {
      attachTo: document.body,
    });

    try {
      const flow = (async () => {
        const first = await confirmAction({ message: 'Step 1', variant: 'danger' });
        if (!first) return 'cancelled-1';
        const second = await confirmAction({ message: 'Step 2', variant: 'danger' });
        return second ? 'confirmed-both' : 'cancelled-2';
      })();

      await flushPromises();
      await nextTick();
      const body = new DOMWrapper(document.body);
      expect(body.find('[role="alertdialog"]').exists()).toBe(true);
      expect(body.text()).toContain('Step 1');

      const buttons1 = body.findAll('[role="alertdialog"] button');
      await buttons1[buttons1.length - 1].trigger('click');
      await flushPromises();
      await nextTick();

      // 第二个确认弹窗必须保持打开并显示 Step 2，而不是被自动关闭
      expect(body.find('[role="alertdialog"]').exists()).toBe(true);
      expect(body.text()).toContain('Step 2');

      const buttons2 = body.findAll('[role="alertdialog"] button');
      await buttons2[buttons2.length - 1].trigger('click');
      await flushPromises();
      await nextTick();

      expect(await flow).toBe('confirmed-both');
    } finally {
      wrapper.unmount();
      document.body.innerHTML = '';
    }
  });
});
