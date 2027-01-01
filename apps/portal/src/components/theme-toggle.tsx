"use client";

import { useEffect, useSyncExternalStore } from "react";

export const THEME_STORAGE_KEY = "henukit:theme";
export type PortalTheme = "light" | "dark";

export function nextPortalTheme(theme: PortalTheme): PortalTheme {
  return theme === "dark" ? "light" : "dark";
}

function readStoredTheme(): PortalTheme | null {
  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY);
    return stored === "dark" || stored === "light" ? stored : null;
  } catch {
    return null;
  }
}

function applyTheme(theme: PortalTheme) {
  document.documentElement.classList.toggle("dark", theme === "dark");
  document.documentElement.style.colorScheme = theme;
}

function subscribeToTheme(onChange: () => void) {
  const observer = new MutationObserver(onChange);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
  return () => observer.disconnect();
}

function getThemeSnapshot(): PortalTheme {
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

export default function ThemeToggle() {
  const theme = useSyncExternalStore(subscribeToTheme, getThemeSnapshot, () => "light" as PortalTheme);

  useEffect(() => {
    const stored = readStoredTheme();
    const initial = stored ?? (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
    applyTheme(initial);
  }, []);

  const toggle = () => {
    const next = nextPortalTheme(theme);
    applyTheme(next);
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, next);
    } catch {
      // Keep the session theme even when storage is unavailable.
    }
  };

  return (
    <button
      type="button"
      onClick={toggle}
      aria-label={theme === "dark" ? "切换浅色主题" : "切换暗色主题"}
      aria-pressed={theme === "dark"}
      className="inline-flex min-h-11 items-center gap-1.5 underline-offset-4 transition-colors hover:text-ink hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring"
    >
      <span aria-hidden="true">{theme === "dark" ? "☼" : "◐"}</span>
      {theme === "dark" ? "浅色" : "暗色"}
    </button>
  );
}
