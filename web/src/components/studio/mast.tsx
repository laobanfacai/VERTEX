"use client";

import type { ReactNode } from "react";

import { PanelLeft, PanelLeftClose } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useSidebar } from "@/components/ui/sidebar";

export function hasStudio(path: string) {
  return /^\/system\/(rbac|logs|reports|notify)\/?$/.test(path);
}

export function StudioMast({
  pinned,
  onPin,
  trail,
  children,
}: {
  pinned: boolean;
  onPin?: () => void;
  trail: ReactNode;
  children: ReactNode;
}) {
  const { i18n } = useTranslation();
  const { toggleSidebar, openMobile } = useSidebar();
  const english = i18n.language === "en-US";
  const labels = english ? ["Use menu drawer", "Pin sidebar"] : ["改用抽屉菜单", "固定侧栏"];
  const pinLabel = labels[pinned ? 0 : 1];
  return (
    <div className="vx-mast">
      <div className="vx-mast__left">
        <button
          className="vx-mast__button"
          type="button"
          onClick={toggleSidebar}
          aria-label={english ? "Toggle menu" : "切换菜单"}
          aria-expanded={pinned ? undefined : openMobile}
          data-sidebar="trigger"
        >
          <span aria-hidden="true">
            <i />
            <i />
            <i />
            <i />
          </span>
        </button>
        <strong className="vx-mast__brand">VERTEX</strong>
        {onPin && (
          <button
            type="button"
            className="vx-mast__pin"
            title={pinLabel}
            aria-label={pinLabel}
            aria-pressed={pinned}
            onClick={onPin}
          >
            {pinned ? <PanelLeftClose size={16} /> : <PanelLeft size={16} />}
          </button>
        )}
        <div className="vx-mast__path">{trail}</div>
      </div>
      <div className="vx-mast__tools">{children}</div>
    </div>
  );
}
