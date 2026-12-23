/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_BASE_URL?: string;
  readonly VITE_AUTH_BASE_URL?: string;
  readonly VITE_API_MOCK?: string;
  readonly VITE_API_PROXY_TARGET?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

declare module 'virtual:portal-shared' {
  const words: import('./i18n').RouteDictionaries;
  export default words;
}

declare module 'virtual:portal-admin' {
  const words: import('./i18n').RouteDictionaries;
  export default words;
}
