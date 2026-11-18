"use client";

import * as React from "react";

import { Check, Palette } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { persistSkin, readSkin, type VxSkin, VX_SKIN_LABELS, VX_SKINS } from "@/lib/preferences/skin";

// One-line description shown under each skin name in the picker.
const SKIN_DESC: Record<VxSkin, string> = {
  graphite: "标准石墨仪表，克制中性",
  live: "实时活动卡片，信号高亮",
  calm: "静谧磨砂玻璃，柔光呼吸",
};

// A tiny swatch that previews each skin's stage + accent.
const SKIN_SWATCH: Record<VxSkin, { bg: string; dot: string }> = {
  graphite: { bg: "#1d1d20", dot: "#b6f03a" },
  live: { bg: "#050506", dot: "#b6f03a" },
  calm: { bg: "#050506", dot: "#3fb950" },
};

// Picks the VERTEX UI skin (graphite / live / calm). Visual only; persisted to
// localStorage and applied via a `data-vx-skin` attribute on <html>.
export function SkinSwitcher() {
  const [skin, setSkin] = React.useState<VxSkin>("graphite");

  React.useEffect(() => {
    setSkin(readSkin());
  }, []);

  const choose = (next: VxSkin) => {
    persistSkin(next);
    setSkin(next);
  };

  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger asChild>
          <DropdownMenuTrigger asChild>
            <Button
              size="icon"
              variant="ghost"
              aria-label={`界面主题：${VX_SKIN_LABELS[skin]}`}
              data-active={skin !== "graphite" ? "true" : undefined}
            >
              <Palette />
            </Button>
          </DropdownMenuTrigger>
        </TooltipTrigger>
        <TooltipContent>界面主题：{VX_SKIN_LABELS[skin]}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuLabel>界面主题</DropdownMenuLabel>
        <DropdownMenuSeparator />
        {VX_SKINS.map((s) => (
          <DropdownMenuItem key={s} onSelect={() => choose(s)} className="gap-3 py-2">
            <span
              aria-hidden
              className="flex size-7 flex-none items-center justify-center rounded-md"
              style={{ background: SKIN_SWATCH[s].bg, boxShadow: "inset 0 0 0 1px rgba(255,255,255,.08)" }}
            >
              <span className="size-2 rounded-full" style={{ background: SKIN_SWATCH[s].dot }} />
            </span>
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="text-sm font-medium">{VX_SKIN_LABELS[s]}</span>
              <span className="text-muted-foreground truncate text-xs">{SKIN_DESC[s]}</span>
            </span>
            <Check className={cn("size-4 flex-none", skin === s ? "opacity-100" : "opacity-0")} />
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
