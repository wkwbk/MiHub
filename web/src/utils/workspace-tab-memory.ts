import { SETTINGS_ACTIVE_TAB_STORAGE_KEY } from '@/utils/dashboard-deeplink.js';
import { removeSessionPreference } from '@/utils/session-preference.js';

export const DASHBOARD_ACTIVE_TAB_STORAGE_KEY = 'mihub_dashboard_active_tab';
export const SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY = 'mihub_subscription_hub_active_tab';
export const NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY = 'mihub_node_sources_active_tab';
export const AGENT_HUB_ACTIVE_TAB_STORAGE_KEY = 'mihub_agent_hub_active_tab';
export const LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY = 'mihub_logs_center_active_tab';
export { SETTINGS_ACTIVE_TAB_STORAGE_KEY };

export const ALL_WORKSPACE_TAB_STORAGE_KEYS = [
  DASHBOARD_ACTIVE_TAB_STORAGE_KEY,
  SUBSCRIPTION_HUB_ACTIVE_TAB_STORAGE_KEY,
  NODE_SOURCES_ACTIVE_TAB_STORAGE_KEY,
  AGENT_HUB_ACTIVE_TAB_STORAGE_KEY,
  LOGS_CENTER_ACTIVE_TAB_STORAGE_KEY,
  SETTINGS_ACTIVE_TAB_STORAGE_KEY,
] as const;

export function clearRememberedWorkspaceTabs(): void {
  for (const key of ALL_WORKSPACE_TAB_STORAGE_KEYS) {
    removeSessionPreference(key);
  }
}
