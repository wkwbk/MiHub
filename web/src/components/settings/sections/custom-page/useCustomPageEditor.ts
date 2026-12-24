import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue';
import { getActivePinia } from 'pinia';
import type { CustomPageConfig, PortalCustomPageConfig } from '@/core/types.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { buildCustomPageAiPrompt } from '@/utils/custom-page-ai-prompt.js';
import { parseCustomPageSource } from '@/utils/custom-page-source.js';
import { buildPortalCustomPageAiPrompt } from '@/utils/portal-page-ai-prompt.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { pickLocalFile } from '@/utils/import-file.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

export type CustomPageEditorMode = 'public' | 'portal';
export type CustomPageCodeTab = 'html' | 'css';

export interface CustomPageTemplateMeta {
  id: string;
  nameKey: string;
  descKey: string;
  badgeKey: string;
}

export interface CustomPageTemplateItem extends CustomPageTemplateMeta {
  layoutPreset: {
    useDefaultLayout: boolean;
    hideHeader: boolean;
    hideFooter: boolean;
    hideBranding: boolean;
  };
  content: string;
  css?: string;
}

export interface PlaceholderDocGroup {
  titleKey: string;
  items: ReadonlyArray<{ key: string; hintKey: string }>;
}

export interface CustomPageEditorConfig {
  mode: CustomPageEditorMode;
  testIdPrefix: 'custom-page' | 'portal-custom-page';
  titleKey: string;
  descKey: string;
  enableLabelKey: string;
  fullscreenTitleKey: string;
  templates: readonly CustomPageTemplateMeta[];
  loadTemplate: (id: string) => Promise<CustomPageTemplateItem | undefined>;
  showTemplateThumbnail?: boolean;
  placeholderChips: readonly string[];
  placeholderDocGroups: readonly PlaceholderDocGroup[];
  buildAiPrompt: (locale: string) => string;
}

export interface CustomPageEditorProps {
  settings: AppSettingsConfig;
  isSaving: boolean;
  saveDisabled: boolean;
  isActive: boolean;
  config: CustomPageEditorConfig;
}

export const PUBLIC_CUSTOM_PAGE_EDITOR_CONFIG: CustomPageEditorConfig = {
  mode: 'public',
  testIdPrefix: 'custom-page',
  titleKey: 'settings.customPageTitle',
  descKey: 'settings.customPageDesc',
  enableLabelKey: 'settings.customPageEnable',
  fullscreenTitleKey: 'settings.customPageFullscreenTitle',
  templates: [
    {
      id: 'editorial-zine',
      nameKey: 'settings.customPageTemplateEditorialZine',
      descKey: 'settings.customPageTemplateEditorialZineDesc',
      badgeKey: 'settings.customPageTemplateEditorialZineBadge',
    },
  ],
  loadTemplate: async (id) => {
    const { CUSTOM_PAGE_TEMPLATES } = await import('@/constants/custom-page-templates.js');
    return CUSTOM_PAGE_TEMPLATES.find((item) => item.id === id);
  },
  showTemplateThumbnail: true,
  placeholderChips: [
    'profiles',
    'announcements',
    'hero',
    'guestbook',
    'theme_toggle',
    'node_count',
    'profile_count',
    'version',
  ],
  placeholderDocGroups: [
    {
      titleKey: 'settings.customPageComponentPlaceholders',
      items: [
        { key: 'profiles', hintKey: 'settings.customPageProfilesHint' },
        { key: 'announcements', hintKey: 'settings.customPageAnnouncementsHint' },
        { key: 'hero', hintKey: 'settings.customPageHeroHint' },
        { key: 'guestbook', hintKey: 'settings.customPageGuestbookHint' },
      ],
    },
    {
      titleKey: 'settings.customPageDataPlaceholders',
      items: [
        { key: 'version', hintKey: 'settings.customPageVersionHint' },
        { key: 'node_count', hintKey: 'settings.customPageNodeCountHint' },
        { key: 'profile_count', hintKey: 'settings.customPageProfileCountHint' },
        { key: 'title', hintKey: 'settings.customPageTitleHint' },
        { key: 'description', hintKey: 'settings.customPageDescriptionHint' },
      ],
    },
  ],
  buildAiPrompt: buildCustomPageAiPrompt,
};

export const PORTAL_CUSTOM_PAGE_EDITOR_CONFIG: CustomPageEditorConfig = {
  mode: 'portal',
  testIdPrefix: 'portal-custom-page',
  titleKey: 'settings.portalCustomPageTitle',
  descKey: 'settings.portalCustomPageDesc',
  enableLabelKey: 'settings.portalCustomPageEnable',
  fullscreenTitleKey: 'settings.portalCustomPageFullscreenTitle',
  templates: [
    {
      id: 'portal-console',
      nameKey: 'settings.portalCustomPageTemplateConsole',
      descKey: 'settings.portalCustomPageTemplateConsoleDesc',
      badgeKey: 'settings.portalCustomPageTemplateConsoleBadge',
    },
  ],
  loadTemplate: async (id) => {
    const { PORTAL_PAGE_TEMPLATES } = await import('@/constants/portal-page-templates.js');
    return PORTAL_PAGE_TEMPLATES.find((item) => item.id === id);
  },
  showTemplateThumbnail: false,
  placeholderChips: [
    'overview',
    'quick_import',
    'multi_socks',
    'theme_toggle',
    'title',
    'sub_name',
    'remaining_traffic',
    'expire_time',
    'node_count',
    'version',
  ],
  placeholderDocGroups: [
    {
      titleKey: 'settings.customPageComponentPlaceholders',
      items: [
        { key: 'overview', hintKey: 'settings.portalCustomPageOverviewHint' },
        { key: 'quick_import', hintKey: 'settings.portalCustomPageQuickImportHint' },
        { key: 'multi_socks', hintKey: 'settings.portalCustomPageMultiSocksHint' },
        { key: 'theme_toggle', hintKey: 'settings.portalCustomPageThemeToggleHint' },
      ],
    },
    {
      titleKey: 'settings.customPageDataPlaceholders',
      items: [
        { key: 'title', hintKey: 'settings.portalCustomPageTitleHint' },
        { key: 'sub_name', hintKey: 'settings.portalCustomPageSubNameHint' },
        { key: 'remaining_traffic', hintKey: 'settings.portalCustomPageTrafficHint' },
        { key: 'expire_time', hintKey: 'settings.portalCustomPageExpireHint' },
        { key: 'node_count', hintKey: 'settings.portalCustomPageNodeCountHint' },
      ],
    },
  ],
  buildAiPrompt: buildPortalCustomPageAiPrompt,
};

export const LAYOUT_SWITCH_ROWS = [
  {
    key: 'useDefaultLayout',
    titleKey: 'settings.customPageUseDefaultLayout',
    descKey: 'settings.customPageUseDefaultLayoutDesc',
  },
  {
    key: 'hideBranding',
    titleKey: 'settings.customPageHideBranding',
    descKey: 'settings.customPageHideBrandingDesc',
  },
  {
    key: 'hideHeader',
    titleKey: 'settings.customPageHideHeader',
    descKey: 'settings.customPageHideHeaderDesc',
  },
  {
    key: 'hideFooter',
    titleKey: 'settings.customPageHideFooter',
    descKey: 'settings.customPageHideFooterDesc',
  },
] as const;

export const FIXED_DISABLED_ROWS = [
  {
    titleKey: 'settings.customPageExternalStylesDisabled',
    descKey: 'settings.customPageExternalStylesDisabledDesc',
  },
  {
    titleKey: 'settings.customPageScriptsDisabled',
    descKey: 'settings.customPageScriptsDisabledDesc',
  },
] as const;

const MAX_HTML_FILE_SIZE = 1.5 * 1024 * 1024;

type EditablePageModel = CustomPageConfig | PortalCustomPageConfig;

export function useCustomPageEditor(
  props: CustomPageEditorProps,
  emitSettingsUpdate: (nextSettings: AppSettingsConfig) => void,
  emitSave: () => void,
) {
  const { t, locale } = useI18n();
  const activePinia = getActivePinia();
  const toastStore = activePinia ? useToastStore() : null;
  const themeStore = activePinia ? useThemeStore() : null;

  const showToast = (message: string, type: 'info' | 'success' | 'warning' | 'error' = 'info'): void => {
    toastStore?.showToast(message, type);
  };

  const rootRef = ref<HTMLDivElement | null>(null);
  const inlineHtmlTextareaRef = ref<HTMLTextAreaElement | null>(null);
  const fullscreenHtmlTextareaRef = ref<HTMLTextAreaElement | null>(null);

  const activeCodeTab = ref<CustomPageCodeTab>('html');
  const previewViewport = ref<'desktop' | 'mobile'>('desktop');
  const previewTheme = ref<'light' | 'dark'>(
    themeStore?.theme === 'dark' ||
      (typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))
      ? 'dark'
      : 'light',
  );
  const isFullscreen = ref(false);
  const showSecurityTooltip = ref(false);
  const showFullscreenSecurityTooltip = ref(false);
  const aiPromptCopied = ref(false);
  let copyResetTimer: ReturnType<typeof setTimeout> | null = null;

  const pageModel = computed<EditablePageModel>(() => {
    if (props.config.mode === 'portal') {
      return {
        ...DEFAULT_SETTINGS.portalCustomPage,
        ...props.settings?.portalCustomPage,
        type: 'html',
      };
    }
    const merged: CustomPageConfig = {
      ...DEFAULT_SETTINGS.customPage,
      ...props.settings?.customPage,
      type: 'html',
    };
    return merged;
  });

  const hasExistingCode = computed(() =>
    Boolean((pageModel.value.content || '').trim() || (pageModel.value.css || '').trim()),
  );

  function updatePage(patch: Partial<CustomPageConfig> | Partial<PortalCustomPageConfig>): void {
    if (props.config.mode === 'portal') {
      emitSettingsUpdate({
        ...props.settings,
        portalCustomPage: {
          ...(pageModel.value as PortalCustomPageConfig),
          ...(patch as Partial<PortalCustomPageConfig>),
          type: 'html',
        },
      });
      return;
    }

    emitSettingsUpdate({
      ...props.settings,
      customPage: {
        ...(pageModel.value as CustomPageConfig),
        ...(patch as Partial<CustomPageConfig>),
        type: 'html',
      },
    });
  }

  const insertPlaceholder = (placeholder: string): void => {
    const token = `{{${placeholder}}}`;
    const current = pageModel.value.content || '';
    const textarea = isFullscreen.value ? fullscreenHtmlTextareaRef.value : inlineHtmlTextareaRef.value;

    if (textarea && typeof textarea.selectionStart === 'number' && typeof textarea.selectionEnd === 'number') {
      const start = textarea.selectionStart;
      const end = textarea.selectionEnd;
      const nextValue = current.slice(0, start) + token + current.slice(end);
      updatePage({ content: nextValue });
      void nextTick(() => {
        const activeEl = isFullscreen.value ? fullscreenHtmlTextareaRef.value : inlineHtmlTextareaRef.value;
        if (activeEl) {
          activeEl.focus();
          const cursor = start + token.length;
          activeEl.setSelectionRange(cursor, cursor);
        }
      });
      return;
    }

    updatePage({ content: current + token });
  };

  const commitApplyTemplate = async (tpl: CustomPageTemplateMeta): Promise<void> => {
    const fullTpl = await props.config.loadTemplate(tpl.id);
    if (!fullTpl) return;
    const parsed = parseCustomPageSource(fullTpl.content, fullTpl.css || '');
    updatePage({
      content: parsed.html,
      css: parsed.css,
      useDefaultLayout: fullTpl.layoutPreset.useDefaultLayout,
      hideHeader: fullTpl.layoutPreset.hideHeader,
      hideFooter: fullTpl.layoutPreset.hideFooter,
      hideBranding: fullTpl.layoutPreset.hideBranding,
    });
    showToast(t('settings.customPageTemplateApplied', { name: t(fullTpl.nameKey) }), 'success');
  };

  const handleTemplateClick = (tpl: CustomPageTemplateMeta, togglePopover: () => void): void => {
    if (!hasExistingCode.value) {
      void commitApplyTemplate(tpl);
      return;
    }
    togglePopover();
  };

  const normalizeFullPageSource = (): void => {
    const parsed = parseCustomPageSource(pageModel.value.content, pageModel.value.css);
    updatePage({
      content: parsed.html,
      css: parsed.css,
    });
    showToast(t('settings.customPageNormalizeApplied'), 'success');
  };

  const readSelectedHtmlFile = async (file: File): Promise<string> => {
    if (typeof file.text === 'function') {
      return file.text();
    }
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result || ''));
      reader.onerror = () => reject(reader.error || new Error(t('settings.customPageImportHtmlFailed')));
      reader.readAsText(file);
    });
  };

  const triggerHtmlImport = async (): Promise<void> => {
    const [file] = await pickLocalFile({ accept: '.html,.htm,text/html', multiple: false });
    if (!file) return;

    try {
      if (typeof file.size === 'number' && file.size > MAX_HTML_FILE_SIZE) {
        const limitMb = (MAX_HTML_FILE_SIZE / 1024 / 1024).toFixed(1);
        showToast(
          t('fileImport.tooLarge', {
            size: (file.size / 1024 / 1024).toFixed(1),
            limit: limitMb,
          }),
          'warning',
        );
        return;
      }

      const rawText = await readSelectedHtmlFile(file);
      if (!rawText.trim()) {
        showToast(t('settings.customPageImportHtmlEmpty'), 'warning');
        return;
      }

      const parsed = parseCustomPageSource(rawText, '');
      updatePage({
        content: parsed.html,
        css: parsed.css,
      });

      const hasStripped = parsed.strippedScripts || parsed.stylesheets.length > 0;
      showToast(
        t(hasStripped ? 'settings.customPageImportHtmlStripped' : 'settings.customPageImportHtmlSuccess', {
          name: file.name,
        }),
        'success',
      );
    } catch {
      showToast(t('settings.customPageImportHtmlFailed'), 'error');
    }
  };

  const copyAiPrompt = async (): Promise<void> => {
    const prompt = props.config.buildAiPrompt(locale.value);
    const copied = await copyTextToClipboard(prompt);
    if (!copied) {
      showToast(t('settings.customPageAiPromptCopyFailed'), 'error');
      return;
    }

    aiPromptCopied.value = true;
    if (copyResetTimer !== null) {
      clearTimeout(copyResetTimer);
    }
    copyResetTimer = setTimeout(() => {
      aiPromptCopied.value = false;
      copyResetTimer = null;
    }, 2000);

    showToast(t('settings.customPageAiPromptCopiedToast'), 'success');
  };

  const handleFullscreenSave = (): void => {
    if (props.saveDisabled || props.isSaving) return;
    emitSave();
  };

  const handleGlobalKeydown = (event: KeyboardEvent): void => {
    if (isFullscreen.value && event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      isFullscreen.value = false;
      return;
    }

    if (pageModel.value.enabled && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      const activeEl = typeof document !== 'undefined' ? document.activeElement : null;
      const isInsideRoot = Boolean(rootRef.value && activeEl && rootRef.value.contains(activeEl));
      if (!isFullscreen.value && !(props.isActive && isInsideRoot)) {
        return;
      }

      event.preventDefault();
      handleFullscreenSave();
    }
  };

  onMounted(() => {
    if (typeof window !== 'undefined') {
      window.addEventListener('keydown', handleGlobalKeydown);
    }
  });

  onUnmounted(() => {
    if (typeof window !== 'undefined') {
      window.removeEventListener('keydown', handleGlobalKeydown);
    }
    if (copyResetTimer !== null) {
      clearTimeout(copyResetTimer);
      copyResetTimer = null;
    }
  });

  return {
    t,
    rootRef,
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
    copyAiPrompt,
    handleFullscreenSave,
  };
}
