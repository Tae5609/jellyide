import { useCallback, useEffect, useState } from 'react';

// Theme registry. To add a theme: add an entry here and a matching
// [data-theme='<id>'] block of CSS variables in index.css. `scheme` is
// the light/dark family, used for the browser's color-scheme and to
// match the OS setting. `icon` is what the switcher shows while the
// theme is active.
export const THEMES = [
  { id: 'dark', label: 'Dark', scheme: 'dark', icon: 'moon' },
  { id: 'light', label: 'Light', scheme: 'light', icon: 'sun' },
];

// The stored preference is a theme id, or 'system' to follow the OS.
export const SYSTEM = 'system';
const STORAGE_KEY = 'jellyide.theme';
const MEDIA = '(prefers-color-scheme: light)';

const findTheme = (id) => THEMES.find((t) => t.id === id);

function systemThemeId() {
  const light = typeof window !== 'undefined' && window.matchMedia?.(MEDIA).matches;
  const scheme = light ? 'light' : 'dark';
  return (THEMES.find((t) => t.scheme === scheme) || THEMES[0]).id;
}

export function readPreference() {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY);
    if (v && (v === SYSTEM || findTheme(v))) return v;
  } catch {
    // Storage blocked: fall through to system.
  }
  return SYSTEM;
}

function writePreference(pref) {
  try {
    if (pref === SYSTEM) window.localStorage.removeItem(STORAGE_KEY);
    else window.localStorage.setItem(STORAGE_KEY, pref);
  } catch {
    // Storage blocked: the choice lasts for this page only.
  }
}

export const resolveTheme = (pref) => (pref === SYSTEM ? systemThemeId() : pref);

export function applyTheme(id) {
  const theme = findTheme(id) || THEMES[0];
  const root = document.documentElement;
  root.dataset.theme = theme.id;
  root.style.colorScheme = theme.scheme;
}

// initTheme applies the saved theme at startup and keeps following the
// OS on every page, including the signed-out ones with no switcher.
// public/index.html runs the same logic inline before paint.
export function initTheme() {
  applyTheme(resolveTheme(readPreference()));
  const mq = window.matchMedia?.(MEDIA);
  mq?.addEventListener?.('change', () => {
    if (readPreference() === SYSTEM) applyTheme(systemThemeId());
  });
}

// useTheme returns the active theme, the stored preference, and cycle(),
// which moves to the next theme in THEMES. Landing back on the theme the
// OS would pick stores 'system' again, so the app keeps following it.
export function useTheme() {
  const [pref, setPref] = useState(readPreference);
  const [systemId, setSystemId] = useState(systemThemeId);

  useEffect(() => {
    const mq = window.matchMedia?.(MEDIA);
    if (!mq) return undefined;
    const onChange = () => setSystemId(systemThemeId());
    mq.addEventListener?.('change', onChange);
    return () => mq.removeEventListener?.('change', onChange);
  }, []);

  const activeId = pref === SYSTEM ? systemId : pref;

  useEffect(() => {
    applyTheme(activeId);
  }, [activeId]);

  const setTheme = useCallback((next) => {
    const value = next === systemThemeId() ? SYSTEM : next;
    writePreference(value);
    setPref(value);
  }, []);

  const cycle = useCallback(() => {
    const i = THEMES.findIndex((t) => t.id === activeId);
    setTheme(THEMES[(i + 1) % THEMES.length].id);
  }, [activeId, setTheme]);

  return { theme: findTheme(activeId) || THEMES[0], preference: pref, setTheme, cycle };
}
