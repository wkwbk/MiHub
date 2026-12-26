<script lang="ts" setup>
import { computed, nextTick, onMounted, ref } from 'vue';
import { AlertCircle, ArrowLeft, Eye, EyeOff, Globe, KeyRound, Loader2, Lock } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import TurnstileWidget from '@/components/ui/TurnstileWidget.vue';
import { extractErrorMessage } from '@/utils/error-handler.js';

interface TurnstileConfig {
  enableForLogin?: boolean;
  siteKey?: string;
}

interface LoginErrorShape {
  code?: string;
  requires2FA?: boolean;
  preAuthToken?: string;
}

const { t } = useI18n();

const password = ref('');
const passwordInput = ref<InstanceType<typeof Input> | null>(null);
const totpCode = ref('');
const totpInput = ref<InstanceType<typeof Input> | null>(null);
const requires2FA = ref(false);
const preAuthToken = ref('');
const isLoading = ref(false);
const error = ref('');
const showPassword = ref(false);
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null);
const turnstileToken = ref('');
// 伪装开启时 /logo.png 对未鉴权请求会被服务端有意 404（指纹防护），
// 这里降级为内联图标，避免登录页出现「图片损坏」占位符。
const logoFailed = ref(false);

const props = withDefaults(
  defineProps<{
    login?: (
      password: string,
      turnstileToken?: string,
      totpCode?: string,
      preAuthToken?: string,
    ) => Promise<unknown> | unknown;
    showBackHome?: boolean;
    turnstileConfig?: TurnstileConfig | null;
  }>(),
  {
    login: undefined,
    showBackHome: true,
    turnstileConfig: null,
  },
);

const useTurnstile = computed(
  () => !requires2FA.value && Boolean(props.turnstileConfig?.enableForLogin && props.turnstileConfig?.siteKey),
);

const handleTurnstileVerify = (token: string) => {
  turnstileToken.value = token || '';
  if (error.value) error.value = '';
};

const handleTurnstileExpire = () => {
  turnstileToken.value = '';
};

const handleTurnstileError = () => {
  turnstileToken.value = '';
  error.value = t('login.turnstileLoadError');
};

const focusPasswordInput = async () => {
  await nextTick();
  passwordInput.value?.focus();
};

const focusTotpInput = async () => {
  await nextTick();
  totpInput.value?.focus();
};

const resetTwoFactorStep = async () => {
  requires2FA.value = false;
  preAuthToken.value = '';
  totpCode.value = '';
  error.value = '';
  await focusPasswordInput();
};

onMounted(focusPasswordInput);

const submitLogin = async () => {
  if (requires2FA.value) {
    if (!totpCode.value.trim()) {
      error.value = t('login.totpRequired');
      await focusTotpInput();
      return;
    }
  } else {
    if (!password.value) {
      error.value = t('login.passwordRequired');
      await focusPasswordInput();
      return;
    }
    if (useTurnstile.value && !turnstileToken.value) {
      error.value = t('login.turnstileRequired');
      return;
    }
  }

  isLoading.value = true;
  error.value = '';
  try {
    if (requires2FA.value) {
      await props.login?.(password.value, '', totpCode.value.trim(), preAuthToken.value);
    } else if (useTurnstile.value) {
      await props.login?.(password.value, turnstileToken.value);
    } else {
      await props.login?.(password.value);
    }
  } catch (err: unknown) {
    const meta = (err && typeof err === 'object' ? err : {}) as LoginErrorShape;
    if (meta.code === 'TOTP_REQUIRED' || (meta.requires2FA && meta.preAuthToken)) {
      requires2FA.value = true;
      preAuthToken.value = meta.preAuthToken || '';
      totpCode.value = '';
      error.value = '';
      await focusTotpInput();
      return;
    }
    if (meta.code === 'TOTP_SESSION_EXPIRED') {
      requires2FA.value = false;
      preAuthToken.value = '';
      totpCode.value = '';
    }
    error.value = extractErrorMessage(err, t('login.unknownError'));
    if (useTurnstile.value) {
      turnstileToken.value = '';
      turnstileRef.value?.reset?.();
    }
  } finally {
    isLoading.value = false;
    if (error.value) {
      if (requires2FA.value) {
        await focusTotpInput();
      } else {
        await focusPasswordInput();
      }
    }
  }
};
</script>

<template>
  <div class="w-full max-w-105 relative z-10 px-6">
    <div class="bezel-card relative overflow-hidden">
      <div class="bezel-card-inner p-6 sm:p-7">
        <div class="flex flex-col items-center relative z-10">
          <div class="w-16 h-16 mb-6 relative group cursor-default">
            <div class="w-full h-full flex items-center justify-center relative z-10">
              <img v-if="!logoFailed" alt="MiHub" height="64" src="/logo.png" width="64" @error="logoFailed = true" />
              <Globe v-else :size="64" aria-hidden="true" class="text-fg-muted" stroke-width="1.5" />
            </div>
          </div>

          <div class="text-center mb-8">
            <h1 class="text-xl font-semibold text-fg mb-1.5 tracking-tight">
              {{ requires2FA ? t('login.totpTitle') : t('login.welcomeBack') }}
            </h1>
            <p class="text-xs text-fg-muted">
              {{ requires2FA ? t('login.totpSubtitle') : t('login.verifyIdentity') }}
            </p>
          </div>
        </div>

        <form class="space-y-5 relative z-10 w-full mb-2" @submit.prevent="submitLogin">
          <div :class="{ 'animate-shake': error }" class="w-full">
            <div v-if="!requires2FA" class="relative w-full group">
              <div
                :class="error ? 'text-status-danger' : 'text-fg-subtle group-focus-within:text-fg'"
                class="absolute inset-y-0 left-0 pl-3.5 flex items-center pointer-events-none transition-colors"
              >
                <Lock v-if="!error" class="h-4 w-4" />
                <AlertCircle v-else class="h-4 w-4" />
              </div>
              <Input
                ref="passwordInput"
                v-model="password"
                :aria-invalid="Boolean(error)"
                :aria-label="t('login.passwordPlaceholder')"
                :class="[
                  error
                    ? 'border-red-500 text-status-danger placeholder-red-400/60 focus:border-red-500'
                    : 'border-line text-fg placeholder:text-fg-subtle focus:border-line-strong',
                ]"
                :disabled="isLoading"
                :placeholder="t('login.passwordPlaceholder')"
                :type="showPassword ? 'text' : 'password'"
                autocomplete="current-password"
                autofocus
                class="h-auto py-2.5 pl-10 pr-10 text-sm"
                @input="error = ''"
              />
              <button
                :aria-label="showPassword ? t('login.hidePassword') : t('login.showPassword')"
                class="absolute inset-y-0 right-0 pr-3.5 flex items-center text-fg-subtle hover:text-fg-muted transition-colors rounded-r-md"
                type="button"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" class="h-4 w-4" />
                <Eye v-else class="h-4 w-4" />
              </button>
            </div>

            <div v-else class="space-y-2.5">
              <div class="relative w-full group">
                <div
                  :class="error ? 'text-status-danger' : 'text-fg-subtle group-focus-within:text-fg'"
                  class="absolute inset-y-0 left-0 pl-3.5 flex items-center pointer-events-none transition-colors"
                >
                  <KeyRound v-if="!error" class="h-4 w-4" />
                  <AlertCircle v-else class="h-4 w-4" />
                </div>
                <Input
                  ref="totpInput"
                  v-model="totpCode"
                  :aria-invalid="Boolean(error)"
                  :aria-label="t('login.totpPlaceholder')"
                  :class="[
                    error
                      ? 'border-red-500 text-status-danger placeholder-red-400/60 focus:border-red-500'
                      : 'border-line text-fg placeholder:text-fg-subtle focus:border-line-strong',
                  ]"
                  :disabled="isLoading"
                  :placeholder="t('login.totpPlaceholder')"
                  autocomplete="one-time-code"
                  class="h-auto py-2.5 pl-10 pr-3.5 text-sm font-mono tracking-wider"
                  inputmode="text"
                  type="text"
                  @input="error = ''"
                />
              </div>
              <div class="flex justify-end">
                <button
                  class="text-[11px] text-fg-muted hover:text-fg hover:underline"
                  type="button"
                  @click="resetTwoFactorStep"
                >
                  {{ t('login.totpBackToPassword') }}
                </button>
              </div>
            </div>

            <transition name="fade">
              <p
                v-if="error"
                class="mt-2 text-center text-xs text-status-danger font-medium wrap-break-word"
                role="alert"
              >
                {{ error }}
              </p>
            </transition>
          </div>

          <div v-if="useTurnstile" class="flex justify-center">
            <TurnstileWidget
              ref="turnstileRef"
              :site-key="turnstileConfig?.siteKey || ''"
              action="login"
              @error="handleTurnstileError"
              @expire="handleTurnstileExpire"
              @verify="handleTurnstileVerify"
            />
          </div>

          <Button :disabled="isLoading" class="w-full relative overflow-hidden" type="submit" variant="default">
            <Loader2 v-if="isLoading" class="h-4 w-4 animate-spin shrink-0 relative z-10" />
            <span class="relative z-10">{{
              isLoading ? t('login.verifying') : requires2FA ? t('login.totpVerifySubmit') : t('login.authorizeLogin')
            }}</span>
          </Button>
        </form>
      </div>

      <div v-if="showBackHome" class="bezel-card-tray justify-center">
        <router-link
          class="inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-xs text-fg-muted hover:text-fg hover:bg-hover font-medium transition-colors"
          to="/"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          {{ t('login.backHome') }}
        </router-link>
      </div>
    </div>
  </div>
</template>

<style scoped>
@keyframes shake {
  0%,
  100% {
    transform: translateX(0);
  }
  25% {
    transform: translateX(-4px);
  }
  75% {
    transform: translateX(4px);
  }
}

.animate-shake {
  animation: shake 0.4s cubic-bezier(0.36, 0.07, 0.19, 0.97) both;
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .animate-shake {
    animation: none !important;
  }
}
</style>
