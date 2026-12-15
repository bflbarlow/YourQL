// YourQL — theme / accent / scale engine (moved verbatim in behavior from main.js).
// Single owner of data-theme, data-ui-scale and accent CSS variables.
// SettingsView imports this module directly; no window.* globals.

import { UpdateGeneralSettings } from "../../wailsjs/go/main/App.js";
import {
  deriveAccent,
  darkenHsl,
  lightenHsl,
  normalizeHex,
} from "./color.js";

const THEME_KEY = "yourql-theme"; // 'light' | 'dark' | 'system'
const ACCENT_KEY = "yourql-accent";
const SCALE_KEY = "yourql-ui-scale";
const DEFAULT_THEME_SELECTION = "light";
const DEFAULT_ACCENT = "#0288d1";

// ==================== Colour helpers ====================
// All colour math now lives in ./color.js (pure + unit-testable). These two
// names are re-exported so any older import path keeps working.
export { darkenHsl as darken, lightenHsl as lighten };

// ==================== Scale ====================
// setScale applies the scale to the DOM and localStorage only (no DB write).
// Startup uses this so the saved scale is applied immediately, without
// re-persisting it on every launch.
function setScale(scale) {
  document.documentElement.setAttribute("data-ui-scale", scale);
  localStorage.setItem(SCALE_KEY, scale);
}

export function applyScale(scale) {
  setScale(scale);
  UpdateGeneralSettings({ scale }).catch(() => {});
}

export function getScale() {
  return localStorage.getItem(SCALE_KEY) || "medium";
}

// ==================== Accent ====================
// Push every accent token (ink + fill + on-accent) for a resolved theme.
// The single place the DOM learns the accent's colours.
export function applyAccentTokens(hex, resolved) {
  const t = deriveAccent(hex, resolved === "dark" ? "dark" : "light");
  const root = document.documentElement;
  // Ink — accent as text / icon / border.
  root.style.setProperty("--color-accent", t.ink);
  root.style.setProperty("--color-accent-hover", t.inkHover);
  root.style.setProperty("--color-accent-light", t.soft);
  root.style.setProperty("--color-accent-border", t.border);
  root.style.setProperty("--color-accent-print", t.print);
  // Fill — accent as a solid background behind white text.
  root.style.setProperty("--accent-fill", t.fill);
  root.style.setProperty("--accent-fill-hover", t.fillHover);
  root.style.setProperty("--on-accent", t.onAccent);
  return t;
}

export function applyAccent(hex) {
  const norm = normalizeHex(hex);
  if (!norm) return;
  localStorage.setItem(ACCENT_KEY, norm);
  applyAccentTokens(norm, resolveTheme(getThemeSelection()));
}

export function getAccent() {
  return localStorage.getItem(ACCENT_KEY) || DEFAULT_ACCENT;
}

// ==================== Theme ====================
export function resolveTheme(selection) {
  if (selection === "system") {
    if (typeof window !== "undefined" && window.matchMedia) {
      return window.matchMedia("(prefers-color-scheme: dark)").matches
        ? "dark"
        : "light";
    }
    return "light";
  }
  return selection;
}

const listeners = new Set();
export function onThemeChange(cb) {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

function notifyTheme(resolved) {
  for (const cb of listeners) {
    try {
      cb(resolved);
    } catch (e) {
      console.error(e);
    }
  }
  if (typeof window !== "undefined") {
    window.dispatchEvent(
      new CustomEvent("theme-change", { detail: { theme: resolved } }),
    );
  }
}

export function applyResolvedTheme(resolved) {
  document.documentElement.setAttribute("data-theme", resolved);
  // Re-derive the accent tokens for this theme (ink lift + fill contrast guard).
  applyAccentTokens(getAccent(), resolved);
  notifyTheme(resolved);
}

export function setThemeSelection(selection) {
  localStorage.setItem(THEME_KEY, selection);
  applyResolvedTheme(resolveTheme(selection));
  UpdateGeneralSettings({ theme: selection }).catch(() => {});
}

export function setAccent(hex) {
  applyAccent(hex);
  const selection = localStorage.getItem(THEME_KEY) || DEFAULT_THEME_SELECTION;
  applyResolvedTheme(resolveTheme(selection));
  UpdateGeneralSettings({ accent: hex }).catch(() => {});
}

export function getThemeSelection() {
  return localStorage.getItem(THEME_KEY) || DEFAULT_THEME_SELECTION;
}

// System preference listener — only meaningful when user chose "system"
if (typeof window !== "undefined" && window.matchMedia) {
  window
    .matchMedia("(prefers-color-scheme: dark)")
    .addEventListener("change", () => {
      if (getThemeSelection() === "system") {
        applyResolvedTheme(resolveTheme("system"));
      }
    });
}

// ==================== Init & DB sync ====================
export async function initFromStorage(GetGeneralSettings) {
  const savedSelection =
    localStorage.getItem(THEME_KEY) || DEFAULT_THEME_SELECTION;
  const savedAccent = localStorage.getItem(ACCENT_KEY) || DEFAULT_ACCENT;
  const savedScale = localStorage.getItem(SCALE_KEY) || "medium";
  applyAccent(savedAccent);
  applyResolvedTheme(resolveTheme(savedSelection));
  // Apply the saved scale up front too, exactly like theme and accent. Without
  // this the page opens at the default size until the user re-picks a scale in
  // Settings (the DB-sync step below used to skip the apply when the DB and
  // localStorage values already matched).
  setScale(savedScale);

  try {
    const settings = await GetGeneralSettings();
    const localTheme = localStorage.getItem(THEME_KEY);
    const localAccent = localStorage.getItem(ACCENT_KEY);
    const localScale = localStorage.getItem(SCALE_KEY);

    const dbTheme = settings.theme;
    const dbAccent = settings.accent;
    const dbScale = settings.scale;

    const hasDBTheme = dbTheme && dbTheme !== "system";
    const hasDBAccent = dbAccent && dbAccent !== DEFAULT_ACCENT;
    const hasDBScale = dbScale && dbScale !== "medium";

    if (localTheme && !hasDBTheme && localTheme !== "system") {
      UpdateGeneralSettings({ theme: localTheme }).catch(() => {});
    }
    if (localAccent && !hasDBAccent && localAccent !== DEFAULT_ACCENT) {
      UpdateGeneralSettings({ accent: localAccent }).catch(() => {});
    }
    if (localScale && !hasDBScale && localScale !== "medium") {
      UpdateGeneralSettings({ scale: localScale }).catch(() => {});
    }

    const finalTheme = hasDBTheme ? dbTheme : localTheme || "light";
    const finalAccent = hasDBAccent ? dbAccent : localAccent || DEFAULT_ACCENT;
    const finalScale = hasDBScale ? dbScale : localScale || "medium";

    if (finalTheme !== localTheme) setThemeSelection(finalTheme);
    if (finalAccent !== localAccent) {
      applyAccent(finalAccent);
      applyResolvedTheme(resolveTheme(finalTheme));
    }
    // Always apply the resolved scale. The old `if (finalScale !== localScale)`
    // guard meant the attribute was never set when the DB and localStorage
    // agreed, so the page opened at the default size every time.
    setScale(finalScale);

    localStorage.setItem(THEME_KEY, finalTheme);
    localStorage.setItem(ACCENT_KEY, finalAccent);
    localStorage.setItem(SCALE_KEY, finalScale);
  } catch {
    // DB not ready or empty — localStorage values already applied above.
  }
}
