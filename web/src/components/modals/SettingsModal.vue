<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from '@/i18n/index.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import SettingsPanel from '@/components/modals/SettingsPanel.vue';
import type { BackupScope } from '@/composables/useBackupLogic.js';
import type { LocalBackupExportParams } from '@/lib/api.js';

const { t } = useI18n();

withDefaults(
  defineProps<{
    show?: boolean;
    exportBackup?: (options?: BackupScope | LocalBackupExportParams) => void;
    importBackup?: () => void;
  }>(),
  {
    show: false,
    exportBackup: undefined,
    importBackup: undefined,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const settingsPanelRef = ref<InstanceType<typeof SettingsPanel> | null>(null);
const isSaving = computed(() => Boolean(settingsPanelRef.value?.isSaving));
const saveDisabled = computed(() => Boolean(settingsPanelRef.value?.saveDisabled));

const handleConfirm = async () => {
  if (!settingsPanelRef.value) return;

  const didSave = await settingsPanelRef.value.handleSave();
  if (didSave) {
    emit('update:show', false);
  }
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="6xl">
      <DialogHeader>
        <div class="bg-transparent px-1 py-0.5">
          <DialogTitle>
            {{ t('settings.title') }}
          </DialogTitle>
        </div>
      </DialogHeader>
      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain p-0">
        <SettingsPanel ref="settingsPanelRef" />
      </div>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button :disabled="saveDisabled" type="button" variant="primary" @click="handleConfirm">
          {{ isSaving ? t('settings.saving') : t('settings.saveChanges') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
