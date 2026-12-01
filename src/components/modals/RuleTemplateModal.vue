<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import RuleTemplateManager from '@/components/settings/sections/ServiceSettings/RuleTemplateManager.vue';
import { useI18n } from '@/i18n/index.js';

withDefaults(
  defineProps<{
    show?: boolean;
    zIndex?: string | number;
  }>(),
  {
    show: false,
    zIndex: 1050000,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [templateId: string];
}>();
const { t } = useI18n();

const managerRef = ref<InstanceType<typeof RuleTemplateManager> | null>(null);
const lastSavedTemplateId = ref('');

const isSaving = computed(() => Boolean(managerRef.value?.isSaving));
const isLoading = computed(() => Boolean(managerRef.value?.isLoading));

function handleManagerSaved(templateId?: string) {
  lastSavedTemplateId.value = templateId || '';
}

async function handleConfirmSave() {
  if (!managerRef.value) return;
  const ok = await managerRef.value.saveTemplates();
  if (ok) {
    emit('saved', lastSavedTemplateId.value);
    emit('update:show', false);
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" :z-index="zIndex" size="5xl">
      <DialogHeader>
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="min-w-0">
            <DialogTitle>
              {{ t('settings.ruleTemplatesTitle') }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted leading-relaxed">
              {{ t('settings.ruleTemplatesDesc') }}
            </p>
          </div>

          <div class="flex shrink-0 items-center gap-2">
            <button
              :disabled="isLoading"
              class="rounded-md border border-line bg-transparent px-3 py-1.5 text-xs font-medium text-fg-muted transition hover:bg-hover hover:text-fg disabled:opacity-50"
              data-testid="modal-refresh-rule-templates"
              type="button"
              @click="managerRef?.refreshTemplates?.()"
            >
              {{ isLoading ? t('settings.ruleTemplatesRefreshing') : t('settings.ruleTemplatesRefresh') }}
            </button>
            <button
              class="rounded-md border border-line bg-transparent px-3 py-1.5 text-xs font-medium text-fg transition hover:bg-hover hover:text-fg"
              data-testid="modal-new-rule-template"
              type="button"
              @click="managerRef?.createTemplate?.()"
            >
              {{ t('settings.ruleTemplatesNew') }}
            </button>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <RuleTemplateManager ref="managerRef" @saved="handleManagerSaved" />
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="isSaving"
          type="button"
          variant="primary"
          @click="handleConfirmSave"
        >
          {{ isSaving ? t('settings.ruleTemplatesSaving') : t('settings.ruleTemplatesSave') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
