"use client";

import { type ReactNode, useEffect, useState } from "react";

import { usePathname } from "next/navigation";

import { useTranslation } from "react-i18next";

import { HeaderStats } from "@/components/header-stats";
import { MotionDirector } from "@/components/motion-director";
import { PointerLight } from "@/components/pointer-light";
import { ReadingPosition } from "@/components/reading-position";
import { hasStudio, StudioMast } from "@/components/studio/mast";
import { Separator } from "@/components/ui/separator";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { useCurrentUser } from "@/hooks/use-current-user";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import { sidebarItems } from "@/navigation/sidebar/sidebar-items";

import { AccountSwitcher } from "./sidebar/account-switcher";
import { LanguageSwitcher } from "./sidebar/language-switcher";
import { LayoutControls } from "./sidebar/layout-controls";
import { SearchDialog } from "./sidebar/search-dialog";
import { SkinSwitcher } from "./sidebar/skin-switcher";
import { ThemeSwitcher } from "./sidebar/theme-switcher";

// 任务详情页保持原样：它自带头部/Tabs 与内边距，这里不再叠加全局头部和 padding。
function isFullBleed(pathname: string) {
  const p = (() => {
    try {
      return decodeURIComponent(pathname);
    } catch {
      return pathname;
    }
  })();
  // 静态导出开了 trailingSlash，列表页自身的 pathname 是 "/function/tasks/"，
  // 先去掉尾斜杠再判前缀，否则列表页会被误判成详情页而丢掉全局头部。
  const normalized = p.replace(/\/+$/, "");
  return normalized.startsWith("/function/tasks/");
}

// Resolves "group / page" for the topbar trail from the same nav source (and
// the same i18n keys) the sidebar uses, so the two can never disagree.
const NAV_KEY: Record<string, string> = {
  operations: "operations",
  workspace: "workspace",
  commands: "commands",
  "llm-records": "llmRecords",
  system: "system",
  "asset-intercept": "assetIntercept",
  knowledge: "knowledge",
  reports: "reports",
  rbac: "rbac",
};

function useTrail(pathname: string): [string, string] | null {
  const { t } = useTranslation();
  const path = (() => {
    try {
      return decodeURIComponent(pathname).replace(/\/+$/, "");
    } catch {
      return pathname;
    }
  })();
  const label = (id: string, fallback: string) => t(`nav.${NAV_KEY[id] ?? id}`, { defaultValue: fallback });
  let best: [string, string] | null = null;
  let bestLen = 0;
  for (const group of sidebarItems) {
    const groupLabel =
      group.id === 1
        ? t("nav.workbench", { defaultValue: group.label })
        : t("nav.configuration", { defaultValue: group.label });
    for (const item of group.items) {
      const candidates: [string, string, string][] = item.subItems
        ? item.subItems.map((sub) => [sub.url, label(item.id, item.title), label(sub.id, sub.title)])
        : [[item.url, groupLabel ?? "", label(item.id, item.title)]];
      for (const [url, parent, title] of candidates) {
        if ((path === url || path.startsWith(`${url}/`)) && url.length > bestLen) {
          best = [parent, title];
          bestLen = url.length;
        }
      }
    }
  }
  return best;
}

export function MainContent({
  children,
  pinned = false,
  onPin,
}: {
  children: ReactNode;
  pinned?: boolean;
  onPin?: () => void;
}) {
  const currentUser = useCurrentUser();
  const pathname = usePathname();
  const [version, setVersion] = useState("");
  const trail = useTrail(pathname);

  useEffect(() => {
    api
      .health()
      .then((h) => setVersion((h.version ?? "").replace(/^v(?=\d)/, "")))
      .catch(() => setVersion(""));
  }, []);

  if (isFullBleed(pathname)) {
    return <>{children}</>;
  }

  const studio = hasStudio(pathname);
  const location = (
    <>
      {trail && (
        <nav aria-label="当前位置" className="vx-trail">
          <span className="vx-trail__parent">{trail[0]}</span>
          <span className="vx-trail__sep" aria-hidden="true">
            /
          </span>
          <span className="vx-trail__current" aria-current="page">
            {trail[1]}
          </span>
        </nav>
      )}
      <ReadingPosition key={pathname} />
    </>
  );
  const actions = (
    <>
      <HeaderStats />
      <SearchDialog />
      {version && <span className="vx-version">v{version}</span>}
      <span className="vx-topbar__tools">
        <LayoutControls />
        <LanguageSwitcher />
        <SkinSwitcher />
        <ThemeSwitcher />
      </span>
      <AccountSwitcher users={[currentUser]} />
    </>
  );
  return (
    <>
      {!studio && <PointerLight />}
      {!studio && <MotionDirector key={pathname} />}
      <a href="#main-content" className="vx-skip">
        跳到主要内容
      </a>
      <header
        className={cn(
          "wsa-topbar vx-topbar flex shrink-0 items-center gap-2",
          studio && "vx-studio-bar",
          "[html[data-navbar-style=sticky]_&]:sticky [html[data-navbar-style=sticky]_&]:top-0 [html[data-navbar-style=sticky]_&]:z-50",
        )}
      >
        {studio ? (
          <StudioMast pinned={pinned} onPin={onPin} trail={location}>
            {actions}
          </StudioMast>
        ) : (
          <div className="vx-topbar__inner flex w-full items-center justify-between gap-3 px-4 lg:px-8">
            <div className="flex min-w-0 items-center gap-2">
              <SidebarTrigger className="-ml-1.5" />
              <Separator orientation="vertical" className="vx-topbar__rule" />
              {location}
            </div>
            <div className="vx-topbar__right flex items-center gap-1">{actions}</div>
          </div>
        )}
      </header>
      <div className="wsa-main-content vx-main min-h-0 min-w-0 flex-1 overflow-x-hidden p-4 has-data-[content-padding=false]:p-0 md:px-8 md:py-7 md:has-data-[content-padding=false]:p-0">
        {children}
      </div>
    </>
  );
}
