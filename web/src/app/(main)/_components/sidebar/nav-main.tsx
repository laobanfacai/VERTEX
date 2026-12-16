"use client";

import * as React from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useTranslation } from "react-i18next";

import { ChevronRight, MailIcon, PlusCircleIcon } from "lucide-react";
import { api } from "@/lib/api";

import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import type {
  NavBadge,
  NavGroup,
  NavMainItem,
  NavMainLinkItem,
  NavMainParentItem,
} from "@/navigation/sidebar/sidebar-items";

interface NavMainProps {
  readonly items: readonly NavGroup[];
}
interface NavItemProps {
  readonly item: NavMainItem;
  readonly isItemActive: (item: NavMainItem) => boolean;
  readonly isSubItemActive: (url: string) => boolean;
  readonly isSubmenuOpen: (item: NavMainParentItem) => boolean;
}

interface NavLinkItemProps {
  readonly item: NavMainLinkItem;
  readonly isActive: boolean;
  readonly showIconFallback: boolean;
}

interface NavLinkIconProps {
  readonly item: NavMainLinkItem;
  readonly showFallback: boolean;
}

interface NavDropdownItemProps {
  readonly item: NavMainParentItem;
  readonly isActive: boolean;
  readonly isSubItemActive: (url: string) => boolean;
}

interface NavCollapsibleItemProps {
  readonly item: NavMainParentItem;
  readonly isActive: boolean;
  readonly defaultOpen: boolean;
  readonly isSubItemActive: (url: string) => boolean;
}

function CollapsedIconFallback({ title }: { title: string }) {
  return (
    <span className="flex size-4 shrink-0 items-center justify-center rounded-xs font-medium text-[10px] outline">
      {title.slice(0, 1)}
    </span>
  );
}

function hasSubItems(item: NavMainItem): item is NavMainParentItem {
  return Boolean(item.subItems?.length);
}

// ---- 「新功能」指示 --------------------------------------------------------
// 旧版给每个新页挂一排绿色 New 标签，既不突出又碍眼。改成一颗安静的小圆点：
// 用户点开过那个页面后自动消失，已读状态记在 localStorage，下次进来不再冒出来。
// 需要「说明」时走悬停 Tooltip（见 DescTooltip），而不是常驻标签。
const NAV_SEEN_KEY = "vertex_nav_seen";

function readSeen(): Set<string> {
  if (typeof window === "undefined") return new Set();
  try {
    const raw = window.localStorage.getItem(NAV_SEEN_KEY);
    return new Set(Array.isArray(JSON.parse(raw ?? "[]")) ? (JSON.parse(raw ?? "[]") as string[]) : []);
  } catch {
    return new Set();
  }
}

function persistSeen(seen: Set<string>) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(NAV_SEEN_KEY, JSON.stringify([...seen]));
  } catch {
    /* ignore quota / private-mode errors */
  }
}

const NavSeenContext = React.createContext<(id: string, badge?: NavBadge) => boolean>(() => false);

// DescTooltip 给侧栏菜单项加右侧悬停说明。有 desc 就显示「标题 + 说明」，
// 没有 desc 时退回到只显示标题（等同旧的折叠态提示）。延迟 400ms，避免扫过即弹。
function DescTooltip({ title, desc, children }: { title: string; desc?: string; children: React.ReactNode }) {
  return (
    <Tooltip delayDuration={400}>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="right" align="center" sideOffset={10} className="max-w-[16rem]">
        <div className="flex flex-col gap-0.5">
          <span className="font-medium">{title}</span>
          {desc ? <span className="text-[11px] leading-snug opacity-70">{desc}</span> : null}
        </div>
      </TooltipContent>
    </Tooltip>
  );
}

// NavNewIndicator 渲染新功能小圆点（或 soon 标签）。是否显示由 NavSeenContext 决定。
function NavNewIndicator({ id, badge }: { id: string; badge?: NavBadge }) {
  const isNew = React.useContext(NavSeenContext);
  if (badge === "soon") {
    return <NavItemBadge badge={badge} />;
  }
  if (!isNew(id, badge)) {
    return null;
  }
  return (
    <SidebarMenuBadge
      aria-hidden
      className="top-1/2 right-2.5 h-auto w-auto min-w-0 -translate-y-1/2 p-0 peer-data-[size=sm]/menu-button:top-1/2 peer-data-[size=default]/menu-button:top-1/2 peer-data-[size=lg]/menu-button:top-1/2"
    >
      <span className="block size-1.5 rounded-full bg-emerald-400/90 shadow-[0_0_5px_rgba(52,211,153,0.85)]" />
    </SidebarMenuBadge>
  );
}

export function NavMain({ items }: NavMainProps) {
  const { t } = useTranslation();
  const navText: Record<string, string> = {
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
  const localized = items.map((group) => ({
    ...group,
    label:
      group.id === 1
        ? t("nav.workbench", { defaultValue: group.label })
        : t("nav.configuration", { defaultValue: group.label }),
    items: group.items.map((item) => ({
      ...item,
      title: t(`nav.${navText[item.id] ?? item.id}`, { defaultValue: item.title }),
      ...(item.subItems
        ? {
            subItems: item.subItems.map((sub) => ({
              ...sub,
              title: t(`nav.${navText[sub.id] ?? sub.id}`, { defaultValue: sub.title }),
            })),
          }
        : {}),
    })),
  }));
  const rawPath = usePathname();
  // 路由段含中文，pathname 可能是百分号编码，解码后再与导航 url 比较，保证高亮命中。
  const path = (() => {
    let decoded = rawPath;
    try {
      decoded = decodeURIComponent(rawPath);
    } catch {
      decoded = rawPath;
    }
    // 静态导出开启了 trailingSlash，usePathname 会带尾斜杠（/chat/），
    // 而导航 url 不带（/chat），导致 `path === item.url` 永远不命中、当前页从不高亮。
    // 统一去掉尾斜杠后再比较。
    return decoded.replace(/\/+$/, "") || "/";
  })();

  // 已读集合：首屏用空集（与 SSR 一致，避免 hydration 抖动），挂载后再读 localStorage。
  const [seen, setSeen] = React.useState<Set<string>>(() => new Set());
  React.useEffect(() => {
    setSeen(readSeen());
  }, []);

  // 当前路由命中某个带 new 的菜单项时，把它标记为已读并落盘，小圆点随即消失。
  React.useEffect(() => {
    const hits: string[] = [];
    for (const group of items) {
      for (const item of group.items) {
        if (hasSubItems(item)) {
          for (const sub of item.subItems) {
            if (sub.badge === "new" && path.startsWith(sub.url)) hits.push(sub.id);
          }
        } else if (item.badge === "new" && path === item.url) {
          hits.push(item.id);
        }
      }
    }
    if (hits.length === 0) return;
    setSeen((prev) => {
      let changed = false;
      const next = new Set(prev);
      for (const id of hits) {
        if (!next.has(id)) {
          next.add(id);
          changed = true;
        }
      }
      if (changed) persistSeen(next);
      return changed ? next : prev;
    });
  }, [path, items]);

  const isNew = React.useCallback((id: string, badge?: NavBadge) => badge === "new" && !seen.has(id), [seen]);

  const isItemActive = (item: NavMainItem) => {
    if (hasSubItems(item)) {
      return item.subItems.some((sub) => path.startsWith(sub.url));
    }

    return path === item.url;
  };

  const isSubItemActive = (url: string) => {
    return path === url;
  };

  const isSubmenuOpen = (item: NavMainParentItem) => {
    return item.subItems.some((sub) => path.startsWith(sub.url));
  };

  return (
    <NavSeenContext.Provider value={isNew}>
      {localized.map((group) => (
        <SidebarGroup key={group.id}>
          {group.label && (
            <SidebarGroupLabel className="group-data-[collapsible=icon]:pointer-events-none">
              {group.label}
            </SidebarGroupLabel>
          )}
          <SidebarGroupContent>
            <SidebarMenu>
              {group.items.map((item) => (
                <NavItem
                  key={item.id}
                  item={item}
                  isItemActive={isItemActive}
                  isSubItemActive={isSubItemActive}
                  isSubmenuOpen={isSubmenuOpen}
                />
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      ))}
    </NavSeenContext.Provider>
  );
}

function NavItem({ item, isItemActive, isSubItemActive, isSubmenuOpen }: NavItemProps) {
  const { state, isMobile } = useSidebar();
  const isCollapsedDesktop = state === "collapsed" && !isMobile;

  if (!hasSubItems(item)) {
    return <NavLinkItem item={item} isActive={isItemActive(item)} showIconFallback={isCollapsedDesktop} />;
  }

  if (isCollapsedDesktop) {
    return <NavDropdownItem item={item} isActive={isItemActive(item)} isSubItemActive={isSubItemActive} />;
  }

  return (
    <NavCollapsibleItem
      item={item}
      isActive={isItemActive(item)}
      defaultOpen={isSubmenuOpen(item)}
      isSubItemActive={isSubItemActive}
    />
  );
}

// InterceptPendingBadge polls /api/intercept/pending every 5 s and shows a red
// count badge when there are unresolved approval requests.
function InterceptPendingBadge() {
  const [count, setCount] = React.useState(0);
  React.useEffect(() => {
    let live = true;
    async function poll() {
      try {
        const list = await api.interceptPending();
        if (live) setCount(list.length);
      } catch {
        /* ignore */
      }
    }
    poll();
    const t = setInterval(poll, 5000);
    return () => {
      live = false;
      clearInterval(t);
    };
  }, []);
  if (count === 0) return null;
  return (
    <SidebarMenuBadge className="flex h-4.5 min-w-[18px] items-center justify-center rounded-full bg-amber-500 px-1 text-[10px] font-semibold leading-none text-white shadow-sm ring-1 ring-amber-400/40">
      {count > 99 ? "99+" : count}
    </SidebarMenuBadge>
  );
}

function NavLinkItem({ item, isActive, showIconFallback }: NavLinkItemProps) {
  return (
    <SidebarMenuItem>
      <DescTooltip title={item.title} desc={item.desc}>
        <SidebarMenuButton asChild aria-disabled={item.disabled} isActive={isActive}>
          <Link
            prefetch={false}
            href={item.url}
            target={item.newTab ? "_blank" : undefined}
            rel={item.newTab ? "noreferrer" : undefined}
          >
            <NavLinkIcon item={item} showFallback={showIconFallback} />
            <span>{item.title}</span>
          </Link>
        </SidebarMenuButton>
      </DescTooltip>
      {item.id === "approvals" ? <InterceptPendingBadge /> : <NavNewIndicator id={item.id} badge={item.badge} />}
    </SidebarMenuItem>
  );
}

function NavLinkIcon({ item, showFallback }: NavLinkIconProps) {
  const Icon = item.icon;

  if (Icon) {
    return <Icon />;
  }

  if (showFallback) {
    return <CollapsedIconFallback title={item.title} />;
  }

  return null;
}

function NavDropdownItem({ item, isActive, isSubItemActive }: NavDropdownItemProps) {
  const Icon = item.icon;

  return (
    <SidebarMenuItem>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <SidebarMenuButton tooltip={item.title} isActive={isActive} disabled={item.disabled}>
            {Icon ? <Icon /> : <CollapsedIconFallback title={item.title} />}
            <span>{item.title}</span>
          </SidebarMenuButton>
        </DropdownMenuTrigger>

        <DropdownMenuContent side="right" align="start" sideOffset={12} className="w-48">
          <DropdownMenuGroup>
            {item.subItems.map((subItem) => {
              const SubIcon = subItem.icon;

              return (
                <DropdownMenuItem key={subItem.id} asChild disabled={subItem.disabled}>
                  <Link
                    prefetch={false}
                    href={subItem.url}
                    target={subItem.newTab ? "_blank" : undefined}
                    rel={subItem.newTab ? "noreferrer" : undefined}
                    aria-current={isSubItemActive(subItem.url) ? "page" : undefined}
                    className="flex items-center gap-2"
                  >
                    {SubIcon && <SubIcon />}
                    <span>{subItem.title}</span>
                  </Link>
                </DropdownMenuItem>
              );
            })}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </SidebarMenuItem>
  );
}

function NavCollapsibleItem({ item, isActive, defaultOpen, isSubItemActive }: NavCollapsibleItemProps) {
  const Icon = item.icon;

  return (
    <Collapsible asChild defaultOpen={defaultOpen} className="group/collapsible">
      <SidebarMenuItem>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton tooltip={item.title} isActive={isActive} disabled={item.disabled}>
            {Icon && <Icon />}
            <span>{item.title}</span>
            <ChevronRight className="ml-auto transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90" />
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <NavNewIndicator id={item.id} badge={item.badge} />

        <CollapsibleContent>
          <SidebarMenuSub>
            {item.subItems.map((subItem) => {
              const SubIcon = subItem.icon;

              return (
                <SidebarMenuSubItem key={subItem.id}>
                  <SidebarMenuSubButton
                    asChild
                    aria-disabled={subItem.disabled}
                    isActive={isSubItemActive(subItem.url)}
                  >
                    <Link
                      prefetch={false}
                      href={subItem.url}
                      target={subItem.newTab ? "_blank" : undefined}
                      rel={subItem.newTab ? "noreferrer" : undefined}
                    >
                      {SubIcon && <SubIcon />}
                      <span>{subItem.title}</span>
                    </Link>
                  </SidebarMenuSubButton>
                </SidebarMenuSubItem>
              );
            })}
          </SidebarMenuSub>
        </CollapsibleContent>
      </SidebarMenuItem>
    </Collapsible>
  );
}

function NavItemBadge({ badge }: { badge?: NavBadge }) {
  if (!badge) {
    return null;
  }

  return (
    <SidebarMenuBadge
      className={cn(
        "rounded-sm border capitalize",
        badge === "new" &&
          "border-green-600 text-green-600 peer-hover/menu-button:text-green-600 peer-data-active/menu-button:text-green-600",
        badge === "soon" && "border-muted-foreground text-muted-foreground",
      )}
    >
      {badge}
    </SidebarMenuBadge>
  );
}
