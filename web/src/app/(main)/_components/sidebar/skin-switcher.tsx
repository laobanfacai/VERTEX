"use client";

import * as React from "react";

import { Sparkles, Square } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { persistSkin, readSkin, type VxSkin, VX_SKIN_LABELS } from "@/lib/preferences/skin";

// Toggles the VERTEX UI skin (graphite ⇄ live). Visual only; persisted to
// localStorage and applied via a `data-vx-skin` attribute on <html>.
export function SkinSwitcher() {
  const [skin, setSkin] = React.useState<VxSkin>("graphite");

  React.useEffect(() => {
    setSkin(readSkin());
  }, []);

  const next: VxSkin = skin === "live" ? "graphite" : "live";
  const toggle = () => {
    persistSkin(next);
    setSkin(next);
  };

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          size="icon"
          variant="ghost"
          onClick={toggle}
          aria-label={`界面主题：${VX_SKIN_LABELS[skin]}，点击切换到${VX_SKIN_LABELS[next]}`}
          data-active={skin === "live" ? "true" : undefined}
        >
          {skin === "live" ? <Sparkles /> : <Square />}
        </Button>
      </TooltipTrigger>
      <TooltipContent>切换到「{VX_SKIN_LABELS[next]}」主题</TooltipContent>
    </Tooltip>
  );
}
