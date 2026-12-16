export type Density = "compact" | "regular" | "relaxed";
export type TextScale = 95 | 100 | 110 | 120;
export type Reading = { density: Density; scale: TextScale; still: boolean };

export const DEFAULT_READING: Reading = { density: "regular", scale: 100, still: false };
export const SCALES: TextScale[] = [95, 100, 110, 120];
export const DENSITIES: Density[] = ["compact", "regular", "relaxed"];

const STORAGE = "vx_reading_v1";

export function readReading(): Reading {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE) ?? "{}");
    return {
      density: DENSITIES.includes(raw?.density) ? raw.density : DEFAULT_READING.density,
      scale: SCALES.includes(raw?.scale) ? raw.scale : DEFAULT_READING.scale,
      still: raw?.still === true,
    };
  } catch {
    return DEFAULT_READING;
  }
}

export function applyReading(settings: Reading | null) {
  const { dataset } = document.documentElement;
  if (!settings) {
    delete dataset.vxDensity;
    delete dataset.vxScale;
    delete dataset.vxMotion;
    return;
  }
  dataset.vxDensity = settings.density;
  dataset.vxScale = String(settings.scale);
  dataset.vxMotion = settings.still ? "reduced" : "system";
}

export function saveReading(settings: Reading) {
  applyReading(settings);
  try {
    localStorage.setItem(STORAGE, JSON.stringify(settings));
  } catch {
    // A tab with blocked storage still supports live changes.
  }
}
