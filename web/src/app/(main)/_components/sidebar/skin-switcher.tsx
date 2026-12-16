"use client";

import { useEffect, useId, useRef, useState } from "react";

import { Check, Minus, Palette, Plus, RotateCcw, X } from "lucide-react";
import { useTranslation } from "react-i18next";

import { MaterialRibbon } from "@/components/form-study/material-ribbon";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { DEFAULT_READING, DENSITIES, type Reading, readReading, SCALES, saveReading } from "@/lib/preferences/reading";
import { applySkin, persistSkin, readSkin, VX_SKINS, type VxSkin } from "@/lib/preferences/skin";

const copy = {
  "zh-CN": {
    title: "外观与阅读",
    style: "界面主题",
    colors: ["石墨", "实时活动", "静谧"],
    density: "界面间距",
    spacing: ["紧凑", "标准", "宽松"],
    type: "正文字号",
    less: "缩小文字",
    more: "放大文字",
    motion: "减少动效",
    follows: "默认跟随系统",
    reset: "恢复默认",
    close: "关闭",
    demo: "预览中",
    saved: "已应用",
  },
  "zh-TW": {
    title: "外觀與閱讀",
    style: "介面主題",
    colors: ["石墨", "即時活動", "靜謐"],
    density: "介面間距",
    spacing: ["緊湊", "標準", "寬鬆"],
    type: "文字大小",
    less: "縮小文字",
    more: "放大文字",
    motion: "減少動態效果",
    follows: "預設跟隨系統",
    reset: "恢復預設",
    close: "關閉",
    demo: "預覽中",
    saved: "已套用",
  },
  "en-US": {
    title: "Appearance",
    style: "Interface theme",
    colors: ["Graphite", "Live", "Calm"],
    density: "Spacing",
    spacing: ["Compact", "Standard", "Roomy"],
    type: "Text size",
    less: "Smaller text",
    more: "Larger text",
    motion: "Reduce motion",
    follows: "Follows your system by default",
    reset: "Reset",
    close: "Close",
    demo: "Preview",
    saved: "Applied",
  },
};

export function SkinSwitcher() {
  const { i18n } = useTranslation();
  const t = copy[i18n.language as keyof typeof copy] ?? copy["zh-CN"];
  const [skin, setSkin] = useState<VxSkin>("graphite");
  const chosen = useRef<VxSkin>("graphite");
  const [hover, setHover] = useState<VxSkin | null>(null);
  const [reading, setReading] = useState(DEFAULT_READING);
  const [open, setOpen] = useState(false);
  const titleId = useId();
  const position = SCALES.indexOf(reading.scale);

  useEffect(() => {
    chosen.current = readSkin();
    setSkin(chosen.current);
    setReading(readReading());
  }, []);

  useEffect(() => {
    if (!open || !hover) return;
    applySkin(hover);
    return () => applySkin(chosen.current);
  }, [hover, open]);

  function changeSkin(next: VxSkin) {
    chosen.current = next;
    setHover(null);
    setSkin(next);
    persistSkin(next);
  }

  function update(patch: Partial<Reading>) {
    const next = { ...reading, ...patch };
    setReading(next);
    saveReading(next);
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        setHover(null);
      }}
    >
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={`${t.style} · ${t.colors[VX_SKINS.indexOf(skin)]}`}
          title={t.title}
        >
          <Palette />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        className="vx-appearance"
        align="end"
        sideOffset={10}
        collisionPadding={10}
        aria-labelledby={titleId}
      >
        <div className="vx-appearance__title">
          <h2 id={titleId}>{t.title}</h2>
          <button
            type="button"
            aria-label={t.close}
            onClick={() => {
              setOpen(false);
              setHover(null);
            }}
          >
            <X size={17} />
          </button>
        </div>
        <MaterialRibbon skin={hover ?? skin} paused={reading.still || !open} />
        <fieldset>
          <legend>{t.style}</legend>
          <div className="vx-appearance__options" onPointerLeave={() => setHover(null)}>
            {VX_SKINS.map((item, i) => (
              <label
                key={item}
                data-tone={item}
                onPointerEnter={(event) => {
                  if (event.pointerType === "mouse") setHover(item);
                }}
              >
                <input
                  name={`${titleId}-skin`}
                  type="radio"
                  checked={skin === item}
                  onChange={() => changeSkin(item)}
                />
                <span className="vx-appearance__swatch">
                  <i />
                  <i />
                  <i />
                  {skin === item && <Check size={14} />}
                </span>
                <span>{t.colors[i]}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <fieldset>
          <legend>{t.density}</legend>
          <div className="vx-appearance__options is-density">
            {DENSITIES.map((d, i) => (
              <label key={d}>
                <input
                  name={`${titleId}-density`}
                  type="radio"
                  checked={reading.density === d}
                  onChange={() => update({ density: d })}
                />
                <span>{t.spacing[i]}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <div className="vx-appearance__row">
          <span>{t.type}</span>
          <div className="vx-appearance__scale">
            <button
              type="button"
              aria-label={t.less}
              disabled={position === 0}
              onClick={() => update({ scale: SCALES[position - 1] })}
            >
              <Minus size={15} />
            </button>
            <output aria-label={t.type}>{reading.scale}%</output>
            <button
              type="button"
              aria-label={t.more}
              disabled={position === SCALES.length - 1}
              onClick={() => update({ scale: SCALES[position + 1] })}
            >
              <Plus size={15} />
            </button>
          </div>
        </div>
        <label className="vx-appearance__row">
          <span>
            {t.motion}
            <small>{t.follows}</small>
          </span>
          <input
            type="checkbox"
            role="switch"
            aria-checked={reading.still}
            checked={reading.still}
            onChange={(e) => update({ still: e.target.checked })}
          />
        </label>
        <div className="vx-appearance__end">
          <button
            type="button"
            onClick={() => {
              changeSkin("graphite");
              update(DEFAULT_READING);
            }}
          >
            <RotateCcw size={14} />
            {t.reset}
          </button>
          <span role="status">
            {hover && hover !== skin ? t.demo : t.saved} · {t.colors[VX_SKINS.indexOf(hover ?? skin)]}
          </span>
        </div>
      </PopoverContent>
    </Popover>
  );
}
