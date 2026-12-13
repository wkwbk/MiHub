import zhCN from '@/i18n/locales/zh-CN.js';
import enUS from '@/i18n/locales/en-US.js';
import { registerLocaleMessages } from '@/i18n/index.js';

// 单元测试可能以同步方式调用 createI18n(...) 或 t(key, {}, ...)，
// 在测试环境中预先注册中英文词典以保持同步语义。
registerLocaleMessages('zh-CN', zhCN);
registerLocaleMessages('en-US', enUS);
