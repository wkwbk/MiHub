const rawVersion = (import.meta.env.VITE_APP_VERSION || '').trim().replace(/^v/i, '');

export const APP_VERSION = rawVersion || '0.0.0-dev';
