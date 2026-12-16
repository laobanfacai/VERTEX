"use client";

import { createContext, useContext, useEffect, useRef, useState } from "react";

import { type StoreApi, useStore } from "zustand";

import { getClientCookie } from "@/lib/cookie.client";
import { type FontKey, fontRegistry } from "@/lib/fonts/registry";
import {
  CONTENT_LAYOUT_VALUES,
  NAVBAR_STYLE_VALUES,
  SIDEBAR_COLLAPSIBLE_VALUES,
  SIDEBAR_VARIANT_VALUES,
} from "@/lib/preferences/layout";
import type { PreferenceKey } from "@/lib/preferences/preferences-config";
import { THEME_MODE_VALUES, THEME_PRESET_VALUES } from "@/lib/preferences/theme";
import { applyThemeMode, subscribeToSystemTheme } from "@/lib/preferences/theme-utils";

import { createPreferencesStore, type PreferencesState } from "./preferences-store";

const PreferencesStoreContext = createContext<StoreApi<PreferencesState> | null>(null);

const FONT_VALUES = Object.keys(fontRegistry) as FontKey[];

function getSafeValue<T extends string>(raw: string | null | undefined, allowed: readonly T[]): T | undefined {
  if (!raw) return undefined;
  return allowed.includes(raw as T) ? (raw as T) : undefined;
}

function restorePreference<T extends string>(key: PreferenceKey, allowed: readonly T[], fallback: T): T {
  const root = document.documentElement;
  const attribute = `data-${key.replaceAll("_", "-")}`;
  const current = root.getAttribute(attribute);
  let saved: T | undefined;
  try {
    saved = getSafeValue(getClientCookie(key), allowed);
  } catch {
    // Cookie access can be blocked in embedded or offline documents.
  }
  const value = saved ?? getSafeValue(current, allowed) ?? fallback;
  if (value !== current) root.setAttribute(attribute, value);
  return value;
}

function restorePreferences(defaults: PreferencesState): Partial<PreferencesState> {
  return {
    themeMode: restorePreference("theme_mode", THEME_MODE_VALUES, defaults.themeMode),
    themePreset: restorePreference("theme_preset", THEME_PRESET_VALUES, defaults.themePreset),
    font: restorePreference("font", FONT_VALUES, defaults.font),
    contentLayout: restorePreference("content_layout", CONTENT_LAYOUT_VALUES, defaults.contentLayout),
    navbarStyle: restorePreference("navbar_style", NAVBAR_STYLE_VALUES, defaults.navbarStyle),
    sidebarVariant: restorePreference("sidebar_variant", SIDEBAR_VARIANT_VALUES, defaults.sidebarVariant),
    sidebarCollapsible: restorePreference(
      "sidebar_collapsible",
      SIDEBAR_COLLAPSIBLE_VALUES,
      defaults.sidebarCollapsible,
    ),
  };
}

export const PreferencesStoreProvider = ({
  children,
  themeMode,
  themePreset,
  font,
  contentLayout,
  navbarStyle,
}: {
  children: React.ReactNode;
  themeMode: PreferencesState["themeMode"];
  themePreset: PreferencesState["themePreset"];
  font: PreferencesState["font"];
  contentLayout: PreferencesState["contentLayout"];
  navbarStyle: PreferencesState["navbarStyle"];
}) => {
  const [store] = useState<StoreApi<PreferencesState>>(() =>
    createPreferencesStore({
      themeMode,
      themePreset,
      font,
      contentLayout,
      navbarStyle,
    }),
  );

  const domSnapshotRef = useRef<Partial<PreferencesState> | null>(null);

  useEffect(() => {
    const domState = restorePreferences(store.getState());
    domSnapshotRef.current = domState;

    store.setState((prev) => ({
      ...prev,
      ...domState,
      isSynced: true,
    }));
  }, [store]);

  useEffect(() => {
    let unsubscribeMedia: (() => void) | undefined;

    const applyFromMode = (mode: PreferencesState["themeMode"]) => {
      unsubscribeMedia?.();
      const resolved = applyThemeMode(mode);
      store.setState((prev) => ({ ...prev, resolvedThemeMode: resolved }));

      if (mode === "system") {
        unsubscribeMedia = subscribeToSystemTheme(() => {
          const next = applyThemeMode("system");
          store.setState((prev) => ({ ...prev, resolvedThemeMode: next }));
        });
      }
    };

    const startMode = domSnapshotRef.current?.themeMode ?? store.getState().themeMode;
    applyFromMode(startMode);

    const unsubscribeStore = store.subscribe((s, p) => {
      if (s.themeMode !== p.themeMode) applyFromMode(s.themeMode);
    });

    return () => {
      unsubscribeMedia?.();
      unsubscribeStore();
    };
  }, [store]);

  return <PreferencesStoreContext.Provider value={store}>{children}</PreferencesStoreContext.Provider>;
};

export const usePreferencesStore = <T,>(selector: (state: PreferencesState) => T): T => {
  const store = useContext(PreferencesStoreContext);
  if (!store) throw new Error("Missing PreferencesStoreProvider");
  return useStore(store, selector);
};
