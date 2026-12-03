<script setup lang="ts">
import {
  Check,
  ChevronDown,
  Code2,
  Loader2,
  Maximize2,
  Minimize2,
  Save,
  ShieldCheck,
  Sparkles,
  Upload,
  Wand2,
} from '@lucide/vue';
import { Switch } from '@/components/ui/switch/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog/index.js';
import SectionHeader from '@/components/settings/SectionHeader.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import CustomPagePreviewPane from '@/components/settings/sections/CustomPagePreviewPane.vue';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import {
  FIXED_DISABLED_ROWS,
  LAYOUT_SWITCH_ROWS,
  useCustomPageEditor,
  type CustomPageEditorConfig,
} from './useCustomPageEditor.js';

const props = withDefaults(
  defineProps<{
    settings: AppSettingsConfig;
    config: CustomPageEditorConfig;
    isSaving?: boolean;
    saveDisabled?: boolean;
    isActive?: boolean;
    embedded?: boolean;
  }>(),
  {
    isSaving: false,
    saveDisabled: false,
    isActive: true,
    embedded: false,
  },
);

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
  save: [];
}>();

const {
  t,
  rootRef,
  htmlFileInputRef,
  inlineHtmlTextareaRef,
  fullscreenHtmlTextareaRef,
  activeCodeTab,
  previewViewport,
  previewTheme,
  isFullscreen,
  showSecurityTooltip,
  showFullscreenSecurityTooltip,
  aiPromptCopied,
  pageModel,
  updatePage,
  insertPlaceholder,
  commitApplyTemplate,
  handleTemplateClick,
  normalizeFullPageSource,
  triggerHtmlImport,
  handleHtmlFileChange,
  copyAiPrompt,
  handleFullscreenSave,
} = useCustomPageEditor(
  props,
  (nextSettings) => emit('update:settings', nextSettings),
  () => emit('save'),
);
</script>

<template>
  <div ref="rootRef" class="space-y-4">
    <input
      ref="htmlFileInputRef"
      accept=".html,.htm,text/html"
      class="hidden"
      :data-testid="`${config.testIdPrefix}-html-file-input`"
      type="file"
      @change="handleHtmlFileChange"
    />

    <component
      :is="embedded ? 'div' : 'section'"
      :class="!embedded ? 'rounded-lg border border-line bg-surface card-shadow p-4 sm:p-6' : ''"
    >
      <SectionHeader
        v-if="!embedded"
        :description="t(config.descKey)"
        :no-margin="!pageModel.enabled"
        :title="t(config.titleKey)"
      >
        <template #actions>
          <Switch
            :data-testid="`${config.testIdPrefix}-enable-switch`"
            :model-value="Boolean(pageModel.enabled)"
            @update:model-value="updatePage({ enabled: Boolean($event) })"
          />
        </template>
      </SectionHeader>

      <div v-if="embedded" :class="pageModel.enabled ? 'mb-5' : ''" class="setting-switch-card">
        <div class="flex items-center gap-1.5 min-w-0">
          <span class="text-xs font-medium text-fg">
            {{ t(config.enableLabelKey || config.titleKey) }}
          </span>
          <SettingHelpTip :content="t(config.descKey)" />
        </div>
        <Switch
          :data-testid="`${config.testIdPrefix}-enable-switch`"
          :model-value="Boolean(pageModel.enabled)"
          class="shrink-0"
          @update:model-value="updatePage({ enabled: Boolean($event) })"
        />
      </div>

      <div v-if="pageModel.enabled" class="space-y-5">
        <!-- 1. 紧凑化顶部配置区：布局与显示选项横向开关组 -->
        <div class="rounded-lg border border-line bg-inset/40 p-3 space-y-2.5">
          <div class="flex items-center justify-between gap-3">
            <span class="text-xs font-semibold text-fg-muted">{{ t('settings.customPageLayoutOptions') }}</span>
            <span
              :title="t('settings.customPageRenderDesc')"
              class="shrink-0 px-2 py-0.5 rounded bg-accent text-accent-fg text-[11px] font-mono font-semibold"
            >
              {{ t('settings.customPageHtmlCssRender') }}
            </span>
          </div>

          <div
            class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-2"
            :data-testid="`${config.testIdPrefix}-layout-options`"
          >
            <div
              v-for="row in LAYOUT_SWITCH_ROWS"
              :key="row.key"
              :title="t(row.descKey)"
              class="flex items-center justify-between gap-2 px-3 py-2 rounded-md border border-line bg-surface/80"
            >
              <span class="text-xs font-medium text-fg truncate">{{ t(row.titleKey) }}</span>
              <Switch
                :model-value="Boolean(pageModel[row.key])"
                @update:model-value="updatePage({ [row.key]: Boolean($event) })"
              />
            </div>
          </div>
        </div>

        <!-- 2. 编辑器工具栏与分屏实时预览区 -->
        <div class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <!-- 左侧：HTML / CSS 切换 + 安全规则 Tooltip -->
            <div class="flex items-center gap-2 flex-wrap">
              <div class="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-line bg-inset p-0.5">
                <button
                  :aria-pressed="activeCodeTab === 'html'"
                  :class="
                    activeCodeTab === 'html'
                      ? 'border-line-strong bg-active font-semibold text-fg'
                      : 'border-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 px-2.5 py-1 rounded border text-xs font-mono font-medium transition-colors"
                  :data-testid="`${config.testIdPrefix}-tab-html`"
                  type="button"
                  @click="activeCodeTab = 'html'"
                >
                  <Code2 class="w-3.5 h-3.5 shrink-0" />
                  <span>{{ t('settings.customPageTabHtml') }}</span>
                  <span
                    v-if="(pageModel.content || '').trim()"
                    class="w-1.5 h-1.5 shrink-0 rounded-full bg-emerald-400"
                    aria-hidden="true"
                  ></span>
                </button>
                <button
                  :aria-pressed="activeCodeTab === 'css'"
                  :class="
                    activeCodeTab === 'css'
                      ? 'border-line-strong bg-active font-semibold text-fg'
                      : 'border-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 px-2.5 py-1 rounded border text-xs font-mono font-medium transition-colors"
                  :data-testid="`${config.testIdPrefix}-tab-css`"
                  type="button"
                  @click="activeCodeTab = 'css'"
                >
                  <span>{{ t('settings.customPageTabCss') }}</span>
                  <span
                    v-if="(pageModel.css || '').trim()"
                    class="w-1.5 h-1.5 shrink-0 rounded-full bg-emerald-400"
                    aria-hidden="true"
                  ></span>
                </button>
              </div>

              <!-- 安全规则 Tooltip -->
              <div class="relative group" @mouseleave="showSecurityTooltip = false">
                <button
                  :aria-expanded="showSecurityTooltip"
                  class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-line bg-transparent text-xs text-fg-muted hover:text-fg hover:bg-hover hover:border-line-strong transition-colors"
                  :data-testid="`${config.testIdPrefix}-security-tooltip-trigger`"
                  type="button"
                  @click="showSecurityTooltip = !showSecurityTooltip"
                >
                  <ShieldCheck class="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                  <span>{{ t('settings.customPageSecurityRules') }}</span>
                </button>

                <div
                  :class="
                    showSecurityTooltip
                      ? 'opacity-100 visible pointer-events-auto'
                      : 'opacity-0 invisible pointer-events-none group-hover:opacity-100 group-hover:visible group-hover:pointer-events-auto group-focus-within:opacity-100 group-focus-within:visible group-focus-within:pointer-events-auto'
                  "
                  class="popover-surface absolute left-0 top-full mt-2 w-80 sm:w-96 max-w-[calc(100vw-2rem)] rounded-lg p-3.5 text-xs z-30 transition-opacity duration-150 space-y-2.5"
                  :data-testid="`${config.testIdPrefix}-security-tooltip`"
                  role="tooltip"
                >
                  <p class="font-semibold text-fg">{{ t('settings.customPageSecurityRulesTitle') }}</p>
                  <div v-for="row in FIXED_DISABLED_ROWS" :key="row.titleKey" class="space-y-1 border-t border-line pt-2">
                    <div class="flex items-center justify-between gap-2">
                      <span class="font-medium text-fg">{{ t(row.titleKey) }}</span>
                      <span
                        class="shrink-0 px-1.5 py-0.5 rounded border border-line text-[10px] font-mono text-fg-muted"
                      >
                        {{ t('settings.customPageFixedDisabled') }}
                      </span>
                    </div>
                    <p class="text-[11px] text-fg-muted leading-relaxed">{{ t(row.descKey) }}</p>
                  </div>
                </div>
              </div>
            </div>

            <!-- 右侧：导入 .html、整理源码、复制 AI 提示词、全屏工作台 -->
            <div class="flex items-center gap-1.5 flex-wrap">
              <button
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                :data-testid="`${config.testIdPrefix}-import-html-btn`"
                type="button"
                @click="triggerHtmlImport"
              >
                <Upload class="w-3.5 h-3.5" />
                <span>{{ t('settings.customPageImportHtml') }}</span>
              </button>

              <button
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                :data-testid="`${config.testIdPrefix}-normalize-btn`"
                type="button"
                @click="normalizeFullPageSource"
              >
                <Wand2 class="w-3.5 h-3.5" />
                <span>{{ t('settings.customPageNormalizeSource') }}</span>
              </button>

              <button
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                :data-testid="`${config.testIdPrefix}-copy-ai-prompt`"
                type="button"
                @click="copyAiPrompt"
              >
                <Check v-if="aiPromptCopied" class="w-3.5 h-3.5 text-emerald-500" />
                <Sparkles v-else class="w-3.5 h-3.5" />
                <span>{{
                  aiPromptCopied ? t('settings.customPageAiPromptCopied') : t('settings.customPageCopyAiPrompt')
                }}</span>
              </button>

              <button
                class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-accent text-accent-fg border border-accent text-xs font-medium hover:opacity-90 transition-opacity"
                :data-testid="`${config.testIdPrefix}-fullscreen-btn`"
                type="button"
                @click="isFullscreen = true"
              >
                <Maximize2 class="w-3.5 h-3.5" />
                <span>{{ t('settings.customPageFullscreenOpen') }}</span>
              </button>
            </div>
          </div>

          <!-- 分屏编辑与实时预览 -->
          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4 items-stretch">
            <!-- 左侧代码区 -->
            <div class="h-[500px] rounded-md border border-line bg-inset flex flex-col overflow-hidden">
              <div
                v-if="activeCodeTab === 'html'"
                class="flex items-center gap-1.5 px-2.5 py-2 border-b border-line bg-surface/60 overflow-x-auto no-scrollbar shrink-0"
              >
                <button
                  v-for="p in config.placeholderChips"
                  :key="p"
                  class="shrink-0 text-[11px] font-mono px-2 py-0.5 bg-transparent text-fg-muted rounded border border-line hover:bg-hover hover:text-fg transition-colors"
                  type="button"
                  @click="insertPlaceholder(p)"
                >
                  {&#123;{{ p }}&#125;}
                </button>
              </div>

              <textarea
                v-if="activeCodeTab === 'html'"
                ref="inlineHtmlTextareaRef"
                :aria-label="t('settings.customPageHtmlContent')"
                :placeholder="
                  t('settings.customPageSourcePlaceholder', {
                    action: t('settings.customPageNormalizeSource'),
                  })
                "
                :value="pageModel.content"
                class="flex-1 w-full min-h-0 resize-none border-0 bg-transparent px-3 py-2.5 font-mono text-xs leading-relaxed text-fg placeholder:text-fg-subtle outline-none focus:outline-none"
                :data-testid="`${config.testIdPrefix}-html-textarea`"
                spellcheck="false"
                @input="updatePage({ content: ($event.target as HTMLTextAreaElement).value })"
              ></textarea>

              <textarea
                v-else
                :aria-label="t('settings.customPageCss')"
                :placeholder="
                  t('settings.customPageCssPlaceholder', {
                    name: t('settings.customPageCss'),
                  })
                "
                :value="pageModel.css"
                class="flex-1 w-full min-h-0 resize-none border-0 bg-transparent px-3 py-2.5 font-mono text-xs leading-relaxed text-fg placeholder:text-fg-subtle outline-none focus:outline-none"
                :data-testid="`${config.testIdPrefix}-css-textarea`"
                spellcheck="false"
                @input="updatePage({ css: ($event.target as HTMLTextAreaElement).value })"
              ></textarea>
            </div>

            <!-- 右侧实时预览区 -->
            <CustomPagePreviewPane
              v-if="config.mode === 'portal'"
              v-model:theme="previewTheme"
              v-model:viewport="previewViewport"
              :content="pageModel.content"
              :css="pageModel.css"
              :hide-branding="Boolean(pageModel.hideBranding)"
              :hide-footer="Boolean(pageModel.hideFooter)"
              :hide-header="Boolean(pageModel.hideHeader)"
              :portal-listen="settings.defaultMultiSocksListen"
              :portal-notice="settings.subPortalNotice"
              :portal-start-port="settings.defaultMultiSocksStartPort"
              :portal-title="settings.subPortalTitle"
              :use-default-layout="pageModel.useDefaultLayout !== false"
              mode="portal"
            />
            <CustomPagePreviewPane
              v-else
              v-model:theme="previewTheme"
              v-model:viewport="previewViewport"
              :announcement="settings.announcement"
              :content="pageModel.content"
              :css="pageModel.css"
              :hero-title2="settings.hero?.title2"
              :hide-branding="Boolean(pageModel.hideBranding)"
              :hide-footer="Boolean(pageModel.hideFooter)"
              :hide-header="Boolean(pageModel.hideHeader)"
              :site-description="settings.hero?.description"
              :site-title="settings.hero?.title1"
              :use-default-layout="pageModel.useDefaultLayout !== false"
            />
          </div>
        </div>

        <!-- 3. 快速应用模板（带轻量覆盖确认） -->
        <div class="pt-1">
          <h3 class="text-xs font-semibold text-fg-muted mb-2.5">
            {{ t('settings.customPageTemplatesTitle') }}
          </h3>
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <ConfirmPopover
              v-for="tpl in config.templates"
              :key="tpl.id"
              :confirm-text="t('settings.customPageOverwriteConfirm')"
              :description="t('settings.customPageApplyConfirm', { name: t(tpl.nameKey) })"
              :title="t('settings.customPageOverwriteTitle')"
              trigger-class="block w-full"
              variant="danger"
              @confirm="commitApplyTemplate(tpl)"
            >
              <template #trigger="{ toggle }">
                <button
                  class="group w-full text-left p-3.5 rounded-lg border border-line bg-inset/60 hover:bg-hover hover:border-line-strong transition-colors flex flex-col gap-3"
                  :data-testid="`${config.testIdPrefix}-template`"
                  type="button"
                  @click="handleTemplateClick(tpl, toggle)"
                >
                  <div
                    v-if="config.showTemplateThumbnail"
                    class="w-full h-20 rounded-md border border-line bg-canvas/90 p-2.5 overflow-hidden relative flex flex-col justify-between"
                    aria-hidden="true"
                  >
                    <div class="flex flex-col items-center gap-1 pt-0.5">
                      <div class="w-12 h-1.5 rounded-full bg-primary-500/40"></div>
                      <div class="w-2/3 h-2 rounded bg-fg/20"></div>
                    </div>
                    <div class="grid grid-cols-3 gap-1 mt-1.5">
                      <div v-for="i in 3" :key="i" class="h-3 rounded bg-surface border border-line"></div>
                    </div>
                    <div class="w-full h-3.5 rounded bg-surface border border-line mt-1"></div>
                  </div>

                  <div class="space-y-1">
                    <div class="flex items-center justify-between gap-2">
                      <span class="text-xs font-semibold text-fg group-hover:text-fg">{{ t(tpl.nameKey) }}</span>
                      <span
                        class="shrink-0 px-1.5 py-0.5 rounded text-[10px] font-medium border border-line bg-surface text-fg-muted"
                      >
                        {{ t(tpl.badgeKey) }}
                      </span>
                    </div>
                    <p class="text-[11px] leading-relaxed text-fg-muted">
                      {{ t(tpl.descKey) }}
                    </p>
                  </div>
                </button>
              </template>
            </ConfirmPopover>
          </div>
        </div>

        <!-- 4. 折叠式占位符参考说明 -->
        <details class="group rounded-md border border-line bg-inset/50 text-xs text-fg-muted leading-relaxed">
          <summary
            class="flex items-center justify-between gap-2 px-4 py-2.5 font-semibold text-fg select-none list-none cursor-pointer"
          >
            <span>{{ t('settings.customPagePlaceholdersTitle') }}</span>
            <ChevronDown class="w-4 h-4 text-fg-muted transition-transform group-open:rotate-180" />
          </summary>
          <div class="px-4 pb-3.5 pt-1 border-t border-line/60 space-y-2">
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-1.5">
              <ul v-for="group in config.placeholderDocGroups" :key="group.titleKey" class="list-disc list-inside space-y-1">
                <li class="font-semibold text-fg">
                  {{ t(group.titleKey) }}
                </li>
                <li v-for="item in group.items" :key="item.key">
                  <strong class="font-mono text-fg-muted">{&#123;{{ item.key }}&#125;}</strong>:
                  {{ t(item.hintKey) }}
                </li>
              </ul>
            </div>
            <p class="text-fg-muted">{{ t('settings.customPageModeHint') }}</p>
          </div>
        </details>
      </div>
    </component>

    <!-- 5. 全屏编辑工作台 -->
    <Dialog :open="isFullscreen && Boolean(pageModel.enabled)" @update:open="(val) => { isFullscreen = val; }">
      <DialogContent
        :aria-describedby="undefined"
        :aria-label="t(config.fullscreenTitleKey)"
        class="top-0 left-0 translate-x-0 translate-y-0 h-full w-full max-w-none sm:max-w-none max-h-none lg:max-h-none rounded-none border-0 bg-canvas"
        :data-testid="`${config.testIdPrefix}-fullscreen-workbench`"
      >
        <header
          class="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 border-b border-line bg-surface shrink-0"
        >
          <div class="flex items-center gap-3 min-w-0 flex-wrap">
            <DialogTitle as-child>
              <span class="text-sm font-semibold text-fg truncate">{{ t(config.fullscreenTitleKey) }}</span>
            </DialogTitle>

            <div class="hidden xl:flex items-center gap-1.5">
              <div
                v-for="row in LAYOUT_SWITCH_ROWS"
                :key="`fs-${row.key}`"
                :title="t(row.descKey)"
                class="flex items-center gap-2 px-2 py-1 rounded border border-line bg-inset/70"
              >
                <span class="text-[11px] font-medium text-fg-muted whitespace-nowrap">{{ t(row.titleKey) }}</span>
                <Switch
                  :model-value="Boolean(pageModel[row.key])"
                  @update:model-value="updatePage({ [row.key]: Boolean($event) })"
                />
              </div>
            </div>
          </div>

          <div class="flex items-center gap-1.5 flex-wrap">
            <div class="relative group" @mouseleave="showFullscreenSecurityTooltip = false">
              <button
                :aria-expanded="showFullscreenSecurityTooltip"
                class="inline-flex h-8 w-8 sm:w-auto sm:px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                type="button"
                @click="showFullscreenSecurityTooltip = !showFullscreenSecurityTooltip"
              >
                <ShieldCheck class="w-3.5 h-3.5 text-emerald-500 shrink-0" />
                <span class="hidden sm:inline">{{ t('settings.customPageSecurityRules') }}</span>
              </button>

              <div
                :class="
                  showFullscreenSecurityTooltip
                    ? 'opacity-100 visible pointer-events-auto'
                    : 'opacity-0 invisible pointer-events-none group-hover:opacity-100 group-hover:visible group-hover:pointer-events-auto group-focus-within:opacity-100 group-focus-within:visible group-focus-within:pointer-events-auto'
                "
                class="popover-surface absolute right-0 top-full mt-2 w-80 sm:w-96 max-w-[calc(100vw-2rem)] rounded-lg p-3.5 text-xs z-30 transition-opacity duration-150 space-y-2.5"
                role="tooltip"
              >
                <p class="font-semibold text-fg">{{ t('settings.customPageSecurityRulesTitle') }}</p>
                <div v-for="row in FIXED_DISABLED_ROWS" :key="row.titleKey" class="space-y-1 border-t border-line pt-2">
                  <div class="flex items-center justify-between gap-2">
                    <span class="font-medium text-fg">{{ t(row.titleKey) }}</span>
                    <span class="shrink-0 px-1.5 py-0.5 rounded border border-line text-[10px] font-mono text-fg-muted">
                      {{ t('settings.customPageFixedDisabled') }}
                    </span>
                  </div>
                  <p class="text-[11px] text-fg-muted leading-relaxed">{{ t(row.descKey) }}</p>
                </div>
              </div>
            </div>

            <button
              class="inline-flex h-8 w-8 sm:w-auto sm:px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="triggerHtmlImport"
            >
              <Upload class="w-3.5 h-3.5 shrink-0" />
              <span class="hidden sm:inline">{{ t('settings.customPageImportHtml') }}</span>
            </button>

            <button
              class="inline-flex h-8 w-8 md:w-auto md:px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="normalizeFullPageSource"
            >
              <Wand2 class="w-3.5 h-3.5 shrink-0" />
              <span class="hidden md:inline">{{ t('settings.customPageNormalizeSource') }}</span>
            </button>

            <button
              class="inline-flex h-8 w-8 md:w-auto md:px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="copyAiPrompt"
            >
              <Check v-if="aiPromptCopied" class="w-3.5 h-3.5 shrink-0 text-emerald-500" />
              <Sparkles v-else class="w-3.5 h-3.5 shrink-0" />
              <span class="hidden md:inline">{{
                aiPromptCopied ? t('settings.customPageAiPromptCopied') : t('settings.customPageCopyAiPrompt')
              }}</span>
            </button>

            <button
              :disabled="saveDisabled || isSaving"
              :title="t('settings.customPageSaveShortcutHint')"
              class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md bg-accent text-accent-fg border border-accent text-xs font-semibold hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed transition-opacity"
              :data-testid="`${config.testIdPrefix}-fullscreen-save`"
              type="button"
              @click="handleFullscreenSave"
            >
              <Loader2 v-if="isSaving" class="w-3.5 h-3.5 shrink-0 animate-spin" />
              <Save v-else class="w-3.5 h-3.5 shrink-0" />
              <span>{{ isSaving ? t('settings.saving') : t('settings.saveChanges') }}</span>
              <kbd
                class="hidden sm:inline-block px-1 py-0.5 text-[10px] leading-none font-mono rounded bg-black/15 dark:bg-white/15"
              >
                Ctrl+S
              </kbd>
            </button>

            <button
              class="inline-flex h-8 px-2.5 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              :data-testid="`${config.testIdPrefix}-fullscreen-close`"
              type="button"
              @click="isFullscreen = false"
            >
              <Minimize2 class="w-3.5 h-3.5 shrink-0" />
              <span>{{ t('settings.customPageFullscreenExit') }}</span>
            </button>
          </div>
        </header>

        <div
          class="flex-1 min-h-0 grid grid-cols-1 lg:grid-cols-2 divide-y lg:divide-y-0 lg:divide-x divide-line overflow-hidden"
        >
          <!-- 全屏左侧代码区 -->
          <div class="min-h-0 h-full flex flex-col bg-inset overflow-hidden">
            <div class="flex items-center justify-between gap-2 px-3 py-2 border-b border-line bg-surface/70 shrink-0">
              <div class="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-line bg-inset p-0.5">
                <button
                  :aria-pressed="activeCodeTab === 'html'"
                  :class="
                    activeCodeTab === 'html'
                      ? 'border-line-strong bg-active font-semibold text-fg'
                      : 'border-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 px-2.5 py-1 rounded border text-xs font-mono font-medium transition-colors"
                  type="button"
                  @click="activeCodeTab = 'html'"
                >
                  <Code2 class="w-3.5 h-3.5 shrink-0" />
                  <span>{{ t('settings.customPageTabHtml') }}</span>
                </button>
                <button
                  :aria-pressed="activeCodeTab === 'css'"
                  :class="
                    activeCodeTab === 'css'
                      ? 'border-line-strong bg-active font-semibold text-fg'
                      : 'border-transparent text-fg-muted hover:text-fg hover:bg-hover'
                  "
                  class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 px-2.5 py-1 rounded border text-xs font-mono font-medium transition-colors"
                  type="button"
                  @click="activeCodeTab = 'css'"
                >
                  <span>{{ t('settings.customPageTabCss') }}</span>
                </button>
              </div>

              <div v-if="activeCodeTab === 'html'" class="flex items-center gap-1 overflow-x-auto no-scrollbar">
                <button
                  v-for="p in config.placeholderChips"
                  :key="`fs-chip-${p}`"
                  class="shrink-0 text-[11px] font-mono px-2 py-0.5 bg-transparent text-fg-muted rounded border border-line hover:bg-hover hover:text-fg transition-colors"
                  type="button"
                  @click="insertPlaceholder(p)"
                >
                  {&#123;{{ p }}&#125;}
                </button>
              </div>
            </div>

            <textarea
              v-if="activeCodeTab === 'html'"
              ref="fullscreenHtmlTextareaRef"
              :aria-label="t('settings.customPageHtmlContent')"
              :placeholder="
                t('settings.customPageSourcePlaceholder', {
                  action: t('settings.customPageNormalizeSource'),
                })
              "
              :value="pageModel.content"
              class="flex-1 w-full min-h-0 resize-none border-0 bg-transparent px-4 py-3 font-mono text-xs leading-relaxed text-fg placeholder:text-fg-subtle outline-none focus:outline-none"
              spellcheck="false"
              @input="updatePage({ content: ($event.target as HTMLTextAreaElement).value })"
            ></textarea>

            <textarea
              v-else
              :aria-label="t('settings.customPageCss')"
              :placeholder="
                t('settings.customPageCssPlaceholder', {
                  name: t('settings.customPageCss'),
                })
              "
              :value="pageModel.css"
              class="flex-1 w-full min-h-0 resize-none border-0 bg-transparent px-4 py-3 font-mono text-xs leading-relaxed text-fg placeholder:text-fg-subtle outline-none focus:outline-none"
              spellcheck="false"
              @input="updatePage({ css: ($event.target as HTMLTextAreaElement).value })"
            ></textarea>
          </div>

          <!-- 全屏右侧实时预览区 -->
          <div class="min-h-0 h-full overflow-hidden">
            <CustomPagePreviewPane
              v-if="config.mode === 'portal'"
              v-model:theme="previewTheme"
              v-model:viewport="previewViewport"
              :content="pageModel.content"
              :css="pageModel.css"
              :hide-branding="Boolean(pageModel.hideBranding)"
              :hide-footer="Boolean(pageModel.hideFooter)"
              :hide-header="Boolean(pageModel.hideHeader)"
              :portal-listen="settings.defaultMultiSocksListen"
              :portal-notice="settings.subPortalNotice"
              :portal-start-port="settings.defaultMultiSocksStartPort"
              :portal-title="settings.subPortalTitle"
              :use-default-layout="pageModel.useDefaultLayout !== false"
              fullscreen
              mode="portal"
            />
            <CustomPagePreviewPane
              v-else
              v-model:theme="previewTheme"
              v-model:viewport="previewViewport"
              :announcement="settings.announcement"
              :content="pageModel.content"
              :css="pageModel.css"
              :hero-title2="settings.hero?.title2"
              :hide-branding="Boolean(pageModel.hideBranding)"
              :hide-footer="Boolean(pageModel.hideFooter)"
              :hide-header="Boolean(pageModel.hideHeader)"
              :site-description="settings.hero?.description"
              :site-title="settings.hero?.title1"
              :use-default-layout="pageModel.useDefaultLayout !== false"
              fullscreen
            />
          </div>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>
