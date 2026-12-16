"use client";

import { useId, useState } from "react";

import {
  ArrowDownUp,
  type LucideIcon,
  Monitor,
  Moon,
  PanelLeft,
  RotateCcw,
  Settings,
  Sun,
  Undo2,
  X,
} from "lucide-react";
import { useTranslation } from "react-i18next";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { type FontKey, fontOptions } from "@/lib/fonts/registry";
import type { ContentLayout, NavbarStyle, SidebarCollapsible, SidebarVariant } from "@/lib/preferences/layout";
import {
  applyContentLayout,
  applyFont,
  applyNavbarStyle,
  applySidebarCollapsible,
  applySidebarVariant,
} from "@/lib/preferences/layout-utils";
import { PREFERENCE_DEFAULTS, type PreferenceValueMap } from "@/lib/preferences/preferences-config";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import { THEME_PRESET_OPTIONS, type ThemeMode, type ThemePreset } from "@/lib/preferences/theme";
import { applyThemePreset } from "@/lib/preferences/theme-utils";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

type Choice<T> = { value: T; label: string; icon?: LucideIcon };

function LayoutRow<T extends string>({
  title,
  value,
  options,
  onChange,
}: {
  title: string;
  value: T;
  options: Choice<T>[];
  onChange: (next: T) => void;
}) {
  const name = useId();
  return (
    <div className="vx-layout__row">
      <span id={name}>{title}</span>
      <div className="vx-layout__choices" role="radiogroup" aria-labelledby={name}>
        {options.map(({ value: key, label, icon: Icon }) => (
          <label key={key}>
            <input type="radio" name={name} checked={key === value} value={key} onChange={() => onChange(key)} />
            <span>
              {Icon && <Icon aria-hidden="true" size={14} />} {label}
            </span>
          </label>
        ))}
      </div>
    </div>
  );
}

export function LayoutControls() {
  const themeMode = usePreferencesStore((s) => s.themeMode);
  const resolvedThemeMode = usePreferencesStore((s) => s.resolvedThemeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);
  const themePreset = usePreferencesStore((s) => s.themePreset);
  const setThemePreset = usePreferencesStore((s) => s.setThemePreset);
  const contentLayout = usePreferencesStore((s) => s.contentLayout);
  const setContentLayout = usePreferencesStore((s) => s.setContentLayout);
  const navbarStyle = usePreferencesStore((s) => s.navbarStyle);
  const setNavbarStyle = usePreferencesStore((s) => s.setNavbarStyle);
  const variant = usePreferencesStore((s) => s.sidebarVariant);
  const setSidebarVariant = usePreferencesStore((s) => s.setSidebarVariant);
  const collapsible = usePreferencesStore((s) => s.sidebarCollapsible);
  const setSidebarCollapsible = usePreferencesStore((s) => s.setSidebarCollapsible);
  const font = usePreferencesStore((s) => s.font);
  const setFont = usePreferencesStore((s) => s.setFont);
  const [open, setOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  const [undo, setUndo] = useState<PreferenceValueMap | null>(null);

  const onThemePresetChange = (preset: ThemePreset) => {
    applyThemePreset(preset);
    setThemePreset(preset);
    void persistPreference("theme_preset", preset);
  };

  const onThemeModeChange = (mode: ThemeMode | "") => {
    if (!mode) return;
    setThemeMode(mode);
    void persistPreference("theme_mode", mode);
  };

  const onContentLayoutChange = (layout: ContentLayout | "") => {
    if (!layout) return;
    applyContentLayout(layout);
    setContentLayout(layout);
    void persistPreference("content_layout", layout);
  };

  const onNavbarStyleChange = (style: NavbarStyle | "") => {
    if (!style) return;
    applyNavbarStyle(style);
    setNavbarStyle(style);
    void persistPreference("navbar_style", style);
  };

  const onSidebarStyleChange = (value: SidebarVariant | "") => {
    if (!value) return;
    setSidebarVariant(value);
    applySidebarVariant(value);
    void persistPreference("sidebar_variant", value);
  };

  const onSidebarCollapseModeChange = (value: SidebarCollapsible | "") => {
    if (!value) return;
    setSidebarCollapsible(value);
    applySidebarCollapsible(value);
    void persistPreference("sidebar_collapsible", value);
  };

  const onFontChange = (value: FontKey | "") => {
    if (!value) return;
    applyFont(value);
    setFont(value);
    void persistPreference("font", value);
  };

  const { i18n } = useTranslation();
  const copy = (zh: string, tw: string, en: string) => {
    if (i18n.language === "zh-TW") return tw;
    return i18n.language?.startsWith("en") ? en : zh;
  };
  const id = useId();
  const title = copy("布局设置", "版面設定", "Layout settings");
  const presetLabel = copy("配色", "配色", "Palette");
  const fontLabel = copy("字体", "字型", "Font");
  const colors = THEME_PRESET_OPTIONS.find((p) => p.value === themePreset)?.primary;

  const applyAll = (prefs: PreferenceValueMap) => {
    onThemePresetChange(prefs.theme_preset);
    onThemeModeChange(prefs.theme_mode);
    onContentLayoutChange(prefs.content_layout);
    onNavbarStyleChange(prefs.navbar_style);
    onSidebarStyleChange(prefs.sidebar_variant);
    onSidebarCollapseModeChange(prefs.sidebar_collapsible);
    onFontChange(prefs.font);
    setScrolled(false);
    setCollapsed(false);
  };

  const restore = () => {
    if (undo) {
      applyAll(undo);
      setUndo(null);
      return;
    }
    setUndo({
      theme_mode: themeMode,
      theme_preset: themePreset,
      content_layout: contentLayout,
      navbar_style: navbarStyle,
      sidebar_variant: variant,
      sidebar_collapsible: collapsible,
      font,
    });
    applyAll(PREFERENCE_DEFAULTS);
  };

  const changeOpen = (isOpen: boolean) => {
    setOpen(isOpen);
    if (!isOpen) {
      setUndo(null);
      setCollapsed(false);
      setScrolled(false);
    }
  };

  return (
    <Popover open={open} onOpenChange={changeOpen}>
      <PopoverTrigger asChild>
        <Button size="icon" variant="ghost" aria-label={title}>
          <Settings />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="vx-layout" align="end" sideOffset={10} collisionPadding={10} aria-labelledby={id}>
        <div className="vx-layout__heading">
          <h2 id={id}>{title}</h2>
          <button type="button" aria-label={copy("关闭", "關閉", "Close")} onClick={() => changeOpen(false)}>
            <X size={17} />
          </button>
        </div>
        <div className="vx-layout__scroll" onChangeCapture={() => setUndo(null)}>
          <div className="vx-layout__preview">
            <div
              className="vx-layout__model"
              data-variant={variant}
              data-narrow={contentLayout === "centered"}
              data-mode={resolvedThemeMode}
              data-rail={collapsed ? collapsible : "expanded"}
              data-offset={scrolled}
              data-scrolls={navbarStyle === "scroll"}
              aria-hidden="true"
            >
              <div className="vx-layout__rail">
                <i />
                <i />
                <i />
                <i />
              </div>
              <div className="vx-layout__sheet">
                <div className="vx-layout__bar" />
                <div className="vx-layout__sample">
                  <b style={{ color: themePreset === "default" ? undefined : colors?.[resolvedThemeMode] }}>Aa</b>
                  <i />
                  <i />
                  <i />
                </div>
              </div>
            </div>
            <div className="vx-layout__test">
              <span>{copy("布局预览", "版面預覽", "Preview")}</span>
              <button type="button" aria-pressed={collapsed} onClick={() => setCollapsed(!collapsed)}>
                <PanelLeft size={14} aria-hidden="true" />
                {copy("收起侧栏", "收合側欄", "Collapse")}
              </button>
              <button type="button" aria-pressed={scrolled} onClick={() => setScrolled(!scrolled)}>
                <ArrowDownUp size={14} aria-hidden="true" />
                {copy("滚动页面", "捲動頁面", "Scroll")}
              </button>
            </div>
          </div>
          <div className="vx-layout__fields">
            <LayoutRow
              title={copy("明暗模式", "明暗模式", "Mode")}
              value={themeMode}
              onChange={onThemeModeChange}
              options={[
                { value: "light", label: copy("浅色", "淺色", "Light"), icon: Sun },
                { value: "dark", label: copy("深色", "深色", "Dark"), icon: Moon },
                { value: "system", label: copy("系统", "系統", "Auto"), icon: Monitor },
              ]}
            />
            <div className="vx-layout__row">
              <span>{presetLabel}</span>
              <Select
                value={themePreset}
                onValueChange={(next: ThemePreset) => {
                  setUndo(null);
                  onThemePresetChange(next);
                }}
              >
                <SelectTrigger size="sm" aria-label={presetLabel}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {THEME_PRESET_OPTIONS.map((preset) => (
                      <SelectItem key={preset.value} value={preset.value}>
                        <span
                          className="vx-layout__swatch"
                          style={{ backgroundColor: preset.primary[resolvedThemeMode] }}
                        />
                        {preset.value === "default" ? copy("默认", "預設", "Default") : preset.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="vx-layout__row">
              <span>{fontLabel}</span>
              <Select
                value={font}
                onValueChange={(next: FontKey) => {
                  setUndo(null);
                  onFontChange(next);
                }}
              >
                <SelectTrigger size="sm" aria-label={fontLabel}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {fontOptions.map((option) => (
                      <SelectItem key={option.key} value={option.key}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="vx-layout__fields">
            <LayoutRow
              title={copy("内容宽度", "內容寬度", "Content")}
              value={contentLayout}
              onChange={onContentLayoutChange}
              options={[
                { value: "centered", label: copy("居中", "置中", "Centered") },
                { value: "full-width", label: copy("全宽", "全寬", "Full width") },
              ]}
            />
            <LayoutRow
              title={copy("顶栏", "頂欄", "Header")}
              value={navbarStyle}
              onChange={(next: NavbarStyle) => {
                onNavbarStyleChange(next);
                setScrolled(true);
              }}
              options={[
                { value: "sticky", label: copy("固定", "固定", "Sticky") },
                { value: "scroll", label: copy("随页滚动", "隨頁捲動", "Scroll") },
              ]}
            />
            <LayoutRow
              title={copy("侧栏样式", "側欄樣式", "Sidebar")}
              value={variant}
              onChange={(next: SidebarVariant) => {
                onSidebarStyleChange(next);
                setCollapsed(false);
              }}
              options={[
                { value: "inset", label: copy("内嵌", "內嵌", "Inset") },
                { value: "sidebar", label: copy("贴边", "靠邊", "Docked") },
                { value: "floating", label: copy("悬浮", "浮動", "Floating") },
              ]}
            />
            <LayoutRow
              title={copy("收起方式", "收合方式", "Collapse")}
              value={collapsible}
              onChange={(next: SidebarCollapsible) => {
                onSidebarCollapseModeChange(next);
                setCollapsed(true);
              }}
              options={[
                { value: "icon", label: copy("保留图标", "保留圖示", "Icons") },
                { value: "offcanvas", label: copy("完全隐藏", "完全隱藏", "Hide") },
              ]}
            />
          </div>
        </div>
        <div className="vx-layout__footer">
          <button type="button" onClick={restore} data-undo={Boolean(undo)}>
            {undo ? <Undo2 size={14} aria-hidden="true" /> : <RotateCcw size={14} aria-hidden="true" />}
            {undo ? copy("撤销重置", "復原重設", "Undo reset") : copy("恢复默认", "還原預設", "Restore defaults")}
          </button>
          <span role="status">
            {undo
              ? copy("已恢复默认设置", "已還原預設值", "Defaults restored")
              : copy("更改即时生效", "變更立即生效", "Changes apply instantly")}
          </span>
        </div>
      </PopoverContent>
    </Popover>
  );
}
