<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Check, RefreshCw } from '@lucide/vue';
import type { GuestbookConfig, TurnstileConfig } from '@/core/types.js';
import { submitPublicGuestbook } from '@/lib/api/resources.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import TurnstileWidget from '@/components/ui/TurnstileWidget.vue';
import { useI18n } from '@/i18n/index.js';
import { getActivePinia } from 'pinia';
import { useSessionStore } from '@/stores/useSessionStore.js';

const { t } = useI18n();
const sessionStore = getActivePinia() ? useSessionStore() : null;

const props = withDefaults(
  defineProps<{
    show?: boolean;
    config?: Partial<GuestbookConfig> & { turnstile?: Partial<TurnstileConfig> | null };
  }>(),
  {
    show: false,
    config: () => ({ enabled: false }),
  },
);

const emit = defineEmits<{
  close: [];
}>();

const turnstileConfig = computed<Partial<TurnstileConfig> | null>(
  () => props.config?.turnstile || sessionStore?.publicConfig?.turnstile || null,
);
const useTurnstile = computed(() =>
  Boolean(turnstileConfig.value?.enableForGuestbook && turnstileConfig.value?.siteKey),
);
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null);
const turnstileToken = ref('');

const form = ref({
  nickname: '',
  content: '',
  type: 'general',
  captcha: '',
});

const captcha = ref({
  num1: 0,
  num2: 0,
  operator: '+',
  answer: 0,
});

const submitting = ref(false);
const showSuccess = ref(false);
const errorMsg = ref('');

const generateCaptcha = () => {
  const operators = ['+', '-'];
  const operator = operators[Math.floor(Math.random() * operators.length)];
  let num1 = Math.floor(Math.random() * 20) + 1;
  let num2 = Math.floor(Math.random() * 20) + 1;

  if (operator === '-' && num1 < num2) {
    [num1, num2] = [num2, num1];
  }

  captcha.value = {
    num1,
    num2,
    operator,
    answer: operator === '+' ? num1 + num2 : num1 - num2,
  };
  form.value.captcha = '';
};

const resetVerification = () => {
  if (useTurnstile.value) {
    turnstileToken.value = '';
    turnstileRef.value?.reset?.();
  } else {
    generateCaptcha();
  }
};

const handleTurnstileVerify = (token: string) => {
  turnstileToken.value = token || '';
  if (errorMsg.value) errorMsg.value = '';
};

const handleTurnstileExpire = () => {
  turnstileToken.value = '';
};

const handleTurnstileError = () => {
  turnstileToken.value = '';
  errorMsg.value = t('guestbook.turnstileLoadError');
};

const resetForm = () => {
  form.value = { nickname: '', content: '', type: 'general', captcha: '' };
  showSuccess.value = false;
  errorMsg.value = '';
  turnstileToken.value = '';
  if (useTurnstile.value) {
    turnstileRef.value?.reset?.();
  } else {
    generateCaptcha();
  }
};

watch(
  () => props.show,
  (newVal) => {
    if (newVal) {
      resetForm();
    }
  },
  { immediate: true },
);

const closeModal = () => {
  emit('close');
};

const submitMessage = async () => {
  errorMsg.value = '';

  if (!form.value.content || !form.value.content.trim()) {
    errorMsg.value = t('guestbook.contentRequired');
    return;
  }

  if (useTurnstile.value) {
    if (!turnstileToken.value) {
      errorMsg.value = t('guestbook.turnstileRequired');
      return;
    }
  } else if (parseInt(form.value.captcha) !== captcha.value.answer) {
    errorMsg.value = t('guestbook.captchaError');
    generateCaptcha();
    return;
  }

  submitting.value = true;
  try {
    const payload: {
      nickname: string;
      content: string;
      type: string;
      turnstileToken?: string;
    } = {
      nickname: form.value.nickname,
      content: form.value.content,
      type: form.value.type,
    };
    if (useTurnstile.value) {
      payload.turnstileToken = turnstileToken.value;
    }
    const data = await submitPublicGuestbook(payload);

    if (data.success) {
      showSuccess.value = true;
    } else {
      errorMsg.value = data.message || t('guestbook.submitFailed');
      resetVerification();
    }
  } catch (e: unknown) {
    console.error('Submit guestbook error', e);
    errorMsg.value = extractErrorMessage(e, t('guestbook.networkError'));
    resetVerification();
  } finally {
    submitting.value = false;
  }
};
</script>

<template>
  <Dialog :open="show" @update:open="(value) => !value && closeModal()">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <div class="pr-10">
          <DialogTitle>
            {{ showSuccess ? t('guestbook.submitSuccess') : t('guestbook.submitFeedback') }}
          </DialogTitle>
          <p class="mt-0.5 text-xs text-fg-subtle">
            {{ showSuccess ? t('guestbook.thanksShort') : t('guestbook.feedbackNote') }}
          </p>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div v-if="showSuccess" class="flex flex-col items-center justify-center py-8 text-center animate-fade-in">
          <div class="mb-4 flex h-12 w-12 items-center justify-center rounded-md border border-line bg-transparent">
            <Check class="w-6 h-6 text-emerald-500" />
          </div>
          <p class="max-w-xs text-xs text-fg-subtle">
            {{ t('guestbook.thanksMessage') }}
          </p>
        </div>

        <div v-else class="space-y-4">
          <div>
            <label class="mb-1 block text-xs font-medium text-fg-muted">{{ t('guestbook.feedbackType') }}</label>
            <Select v-model="form.type">
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="general">{{ t('guestbook.typeGeneral') }}</SelectItem>
                <SelectItem value="feature">{{ t('guestbook.typeFeature') }}</SelectItem>
                <SelectItem value="bug">{{ t('guestbook.typeBug') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div>
            <label class="mb-1 block text-xs font-medium text-fg-muted">{{ t('guestbook.nicknameOptional') }}</label>
            <input
              v-model="form.nickname"
              :aria-label="t('settings.guestbookNickname')"
              :placeholder="t('guestbook.nicknamePlaceholder')"
              class="block w-full rounded-md border border-line shadow-none focus:border-line-strong focus:outline-hidden bg-inset text-fg py-2 px-3 text-sm"
              type="text"
            />
          </div>

          <div>
            <label class="mb-1 block text-xs font-medium text-fg-muted">{{ t('guestbook.contentLabel') }}</label>
            <Textarea
              v-model="form.content"
              :placeholder="t('guestbook.contentPlaceholder')"
              class="text-fg py-2 px-3 text-sm resize-none"
              rows="4"
            />
          </div>

          <div>
            <label class="mb-1 block text-xs font-medium text-fg-muted">{{ t('guestbook.captchaLabel') }}</label>
            <TurnstileWidget
              v-if="useTurnstile"
              ref="turnstileRef"
              :site-key="turnstileConfig?.siteKey || ''"
              action="guestbook"
              @error="handleTurnstileError"
              @expire="handleTurnstileExpire"
              @verify="handleTurnstileVerify"
            />
            <div v-else class="flex items-center gap-3">
              <div
                class="min-w-20 select-none rounded-md border border-line bg-inset px-3 py-2 text-center font-mono text-sm font-semibold text-fg"
              >
                {{ captcha.num1 }} {{ captcha.operator }} {{ captcha.num2 }} = ?
              </div>
              <input
                v-model="form.captcha"
                :aria-label="t('settings.guestbookCaptchaAnswer')"
                :placeholder="t('guestbook.captchaPlaceholder')"
                class="block w-24 rounded-md border border-line shadow-none focus:border-line-strong focus:outline-hidden bg-inset text-fg font-mono py-2 px-3 text-sm"
                type="number"
                @keydown.enter="submitMessage"
              />
              <button
                :aria-label="t('common.refreshCaptcha')"
                :title="t('common.refreshCaptcha')"
                class="p-1.5 text-fg-subtle transition-colors hover:text-fg touch-target"
                type="button"
                @click="generateCaptcha"
              >
                <RefreshCw class="w-4 h-4" />
              </button>
            </div>
          </div>

          <div v-if="errorMsg" class="flex items-center gap-1.5 text-xs text-red-500">
            <span class="h-1.5 w-1.5 rounded-full bg-red-500 shrink-0"></span>
            {{ errorMsg }}
          </div>
        </div>
      </div>

      <DialogFooter>
        <div class="flex w-full justify-end gap-2">
          <Button size="sm" type="button" variant="secondary" @click="closeModal">
            {{ showSuccess ? t('common.close') : t('actions.cancel') }}
          </Button>
          <Button
            v-if="!showSuccess"
            :disabled="submitting || !form.content"
            size="sm"
            type="button"
            variant="primary"
            @click="submitMessage"
          >
            {{ submitting ? t('guestbook.submitting') : t('guestbook.submitFeedback') }}
          </Button>
        </div>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<style scoped>
.animate-fade-in {
  animation: fadeIn 0.3s ease-out;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateY(10px);
  }

  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>
