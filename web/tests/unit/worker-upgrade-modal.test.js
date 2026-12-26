import { afterEach, describe, expect, it } from 'vitest';
import { DOMWrapper, flushPromises } from '@vue/test-utils';
import { nextTick } from 'vue';
import WorkerLogsModal from '@/components/agents/modals/WorkerLogsModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';

const workerOnlineA = {
  id: 'w-1',
  name: 'JP-Edge',
  region: 'JP',
  online: true,
  configHash: 'a3f9c21deadbeef',
};

const workerOnlineB = {
  id: 'w-2',
  name: 'SG-Relay',
  region: 'SG',
  online: true,
  configHash: 'b4e8d10deadbeef',
};

const workerOfflineC = {
  id: 'w-3',
  name: 'HK-Down',
  region: 'HK',
  online: false,
  configHash: 'c5f7e20deadbeef',
};

describe('WorkerLogsModal upgrade options and batch upgrade mode', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  function mountModal(props) {
    const res = mountWithPlugins(WorkerLogsModal, {
      attachTo: document.body,
      props: {
        logsShow: false,
        logsWorker: null,
        commandBusy: false,
        ...props,
      },
    });
    wrapper = res.wrapper;
    return { wrapper: res.wrapper, body: new DOMWrapper(document.body) };
  }

  it('places Worker Agent first and selects upgrade_worker by default for single-worker upgrade', async () => {
    const { wrapper: modal, body } = mountModal({
      upgradeShow: true,
      upgradeWorker: workerOnlineA,
    });
    await flushPromises();
    await nextTick();

    const trigger = body.find('[data-slot="select-trigger"]');
    expect(trigger.exists()).toBe(true);
    expect(trigger.text()).toContain('Worker Agent 自身 · 校验并重启');

    await trigger.trigger('pointerdown', { button: 0, ctrlKey: false });
    await trigger.trigger('click');
    await flushPromises();
    await nextTick();

    const options = body.findAll('[role="option"]').map((el) => el.text());
    expect(options[0]).toContain('Worker Agent 自身 · 校验并重启');
    expect(options[1]).toContain('Xray-core');
    expect(options[2]).toContain('sing-box');
    expect(options[3]).toContain('GeoIP / GeoSite');

    await body.find('[data-testid="upgrade-dispatch-btn"]').trigger('click');
    expect(modal.emitted('confirm-upgrade')).toEqual([[workerOnlineA, 'upgrade_worker', '', false]]);
  });

  it('pre-selects only online workers in batch mode, handles toggle/empty state, and emits confirm-batch-upgrade', async () => {
    const { wrapper: modal, body } = mountModal({
      upgradeShow: true,
      upgradeWorker: null,
      upgradeWorkers: [workerOnlineA, workerOnlineB, workerOfflineC],
    });
    await flushPromises();
    await nextTick();

    expect(body.text()).toContain('一键升级所有服务器');
    expect(body.text()).toContain('目标服务器（已选 2/2 台在线）');
    expect(body.text()).toContain('另有 1 台离线服务器已自动跳过');
    expect(body.text()).toContain('JP-Edge');
    expect(body.text()).toContain('SG-Relay');
    expect(body.text()).not.toContain('HK-Down');

    const toggleAllBtn = body.find('[data-testid="batch-upgrade-toggle-all"]');
    expect(toggleAllBtn.text()).toBe('清空');

    await toggleAllBtn.trigger('click');
    await nextTick();
    expect(body.text()).toContain('目标服务器（已选 0/2 台在线）');
    expect(body.find('[data-testid="upgrade-dispatch-btn"]').attributes('disabled')).toBeDefined();

    await toggleAllBtn.trigger('click');
    await nextTick();
    expect(body.text()).toContain('目标服务器（已选 2/2 台在线）');

    // Uncheck first online worker via its checkbox button
    const checkboxes = body.findAll('[role="checkbox"]');
    expect(checkboxes).toHaveLength(2);
    await checkboxes[0].trigger('click');
    await nextTick();
    expect(body.text()).toContain('目标服务器（已选 1/2 台在线）');

    await body.find('[data-testid="upgrade-dispatch-btn"]').trigger('click');
    expect(modal.emitted('confirm-batch-upgrade')).toEqual([[[workerOnlineB], 'upgrade_worker', '', false]]);
  });
});
