import { readonly, ref } from 'vue';

const appDataStaleVersion = ref(0);
const sessionClearVersion = ref(0);

export function getAppDataStaleVersion(): number {
  return appDataStaleVersion.value;
}

export function useAppDataStaleVersion() {
  return readonly(appDataStaleVersion);
}

export function notifyAppDataStale(): void {
  appDataStaleVersion.value += 1;
}

export function useSessionClearVersion() {
  return readonly(sessionClearVersion);
}

export function notifySessionCleared(): void {
  sessionClearVersion.value += 1;
}
