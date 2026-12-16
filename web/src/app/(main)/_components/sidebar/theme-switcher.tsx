"use client";

import type { MouseEvent } from "react";

import { Monitor, Moon, Sun } from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

const THEME_CYCLE = ["light", "dark", "system"] as const;

const labels = {
  "zh-CN": ["浅色", "深色", "跟随系统"],
  "zh-TW": ["淺色", "深色", "跟隨系統"],
  "en-US": ["Light", "Dark", "Use system"],
};

export function ThemeSwitcher() {
  const { i18n } = useTranslation();
  const themeMode = usePreferencesStore((s) => s.themeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);
  const names = labels[i18n.language as keyof typeof labels] ?? labels["zh-CN"];
  const current = THEME_CYCLE.indexOf(themeMode);
  const next = (current + 1) % THEME_CYCLE.length;
  const Icon = [Sun, Moon, Monitor][current];
  const label = `${names[current]} → ${names[next]}`;

  const cycleTheme = (event: MouseEvent<HTMLButtonElement>) => {
    const update = () => {
      setThemeMode(THEME_CYCLE[next]);
      void persistPreference("theme_mode", THEME_CYCLE[next]);
    };
    const root = document.documentElement;
    if (
      !document.startViewTransition ||
      root.dataset.vxMotion === "reduced" ||
      window.matchMedia("(prefers-reduced-motion: reduce)").matches
    ) {
      update();
      return;
    }

    const box = event.currentTarget.getBoundingClientRect();
    const originX = box.left + box.width / 2;
    const originY = box.top + box.height / 2;
    const radius = Math.hypot(
      Math.max(originX, window.innerWidth - originX),
      Math.max(originY, window.innerHeight - originY),
    );
    const transition = document.startViewTransition(update);
    void transition.ready
      .then(() => {
        root.animate(
          {
            clipPath: [`circle(0px at ${originX}px ${originY}px)`, `circle(${radius}px at ${originX}px ${originY}px)`],
          },
          { duration: 450, easing: "cubic-bezier(.25,.8,.25,1)", pseudoElement: "::view-transition-new(root)" },
        );
      })
      .catch(() => {
        /* Superseded transitions still run the preference update. */
      });
  };

  return (
    <Button size="icon" variant="ghost" onClick={cycleTheme} aria-label={label} title={label} className="vx-mode">
      <Icon key={themeMode} />
    </Button>
  );
}
