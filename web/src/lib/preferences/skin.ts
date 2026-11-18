// VERTEX UI skin (visual theme) — an opt-in re-skin layered on top of the
// stock graphite instrument. Purely presentational: it only toggles a
// `data-vx-skin` attribute on <html>, which theme-live.css keys off. No API,
// data, or layout behaviour changes.

export const VX_SKINS = ["graphite", "live", "calm"] as const;
export type VxSkin = (typeof VX_SKINS)[number];

export const VX_SKIN_DEFAULT: VxSkin = "graphite";
const STORAGE_KEY = "vx_skin";

export const VX_SKIN_LABELS: Record<VxSkin, string> = {
  graphite: "石墨",
  live: "实时活动",
  calm: "静谧",
};

export function readSkin(): VxSkin {
  if (typeof window === "undefined") return VX_SKIN_DEFAULT;
  try {
    const v = window.localStorage.getItem(STORAGE_KEY);
    return (VX_SKINS as readonly string[]).includes(v ?? "") ? (v as VxSkin) : VX_SKIN_DEFAULT;
  } catch {
    return VX_SKIN_DEFAULT;
  }
}

/** Writes the attribute on <html> (and nothing when it's the default). */
export function applySkin(skin: VxSkin) {
  if (typeof document === "undefined") return;
  const root = document.documentElement;
  if (skin === VX_SKIN_DEFAULT) {
    root.removeAttribute("data-vx-skin");
  } else {
    root.setAttribute("data-vx-skin", skin);
  }
}

export function persistSkin(skin: VxSkin) {
  try {
    window.localStorage.setItem(STORAGE_KEY, skin);
  } catch {
    /* ignore quota / privacy-mode failures */
  }
  applySkin(skin);
}
