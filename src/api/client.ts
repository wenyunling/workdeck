import type { DesktopApi } from '../shared/types';
import { createHttpApi } from './httpClient';

let cachedApi: DesktopApi | null = null;

export function getDesktopApi(): DesktopApi {
  if (!cachedApi) {
    cachedApi = createHttpApi();
  }
  return cachedApi;
}

export function isDesktopEnv(): boolean {
  return typeof window !== 'undefined' && Boolean(window.__TEMPODESK_GO__ || window.desktopApi);
}
