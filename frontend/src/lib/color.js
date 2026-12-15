// ============================================================================
// color.js — pure colour utilities for the accent system.
//
// No DOM and no Wails imports on purpose, so this module can be imported by
// the browser app *and* by plain-Node tooling (scripts/contrast-lint.mjs).
//
// The accent is used in two very different roles and each needs its own
// treatment, which is exactly what `deriveAccent()` produces:
//
//   ink   — accent as text / icon / border drawn ON a surface.
//           Must stay legible against the surface, so in dark mode it is
//           LIGHTENED and in light mode DARKENED until it meets WCAG AA.
//
//   fill  — accent as a SOLID background with white text on top.
//           Must stay dark enough for white text, so it is auto-ADJUSTED
//           (darkened) until white text reaches WCAG AA — never lightened.
//
// Lightness edits happen in OKLCH (perceptual), not HSL: HSL lighten(+30%)
// is what blew a teal accent (#00695c) up into glowing cyan (#03ffe0).
// ============================================================================

export const WHITE = "#ffffff";
export const NEAR_BLACK = "#111113";

// The reference surfaces the accent renders against.
const LIGHT_SURFACE = "#ffffff";
const DARK_SURFACE = "#303030";

// WCAG AA: 4.5:1 for normal text. Icons / borders / focus rings only need
// 3:1, but staying at 4.5 everywhere is simpler and safer.
export const AA_TEXT = 4.5;

// ---------------------------------------------------------------------------
// Hex helpers
// ---------------------------------------------------------------------------

export function normalizeHex(hex) {
  if (typeof hex !== "string") return null;
  let h = hex.trim().replace(/^#/, "");
  if (h.length === 3)
    h = h
      .split("")
      .map((c) => c + c)
      .join("");
  if (!/^[0-9a-fA-F]{6}$/.test(h)) return null;
  return "#" + h.toLowerCase();
}

export function hexToRgb(hex) {
  const h = normalizeHex(hex) || "#000000";
  return {
    r: parseInt(h.slice(1, 3), 16),
    g: parseInt(h.slice(3, 5), 16),
    b: parseInt(h.slice(5, 7), 16),
  };
}

export function rgbToHex(r, g, b) {
  const c = (v) => Math.max(0, Math.min(255, Math.round(v)));
  return (
    "#" +
    [c(r), c(g), c(b)]
      .map((v) => v.toString(16).padStart(2, "0"))
      .join("")
  );
}

export function rgba(hex, alpha) {
  const { r, g, b } = hexToRgb(hex);
  return `rgba(${r},${g},${b},${alpha})`;
}

// ---------------------------------------------------------------------------
// WCAG relative luminance & contrast
// ---------------------------------------------------------------------------

function srgbToLinear(v) {
  v /= 255;
  return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
}

export function relLuminance(hex) {
  const { r, g, b } = hexToRgb(hex);
  return (
    0.2126 * srgbToLinear(r) +
    0.7152 * srgbToLinear(g) +
    0.0722 * srgbToLinear(b)
  );
}

export function contrast(a, b) {
  const L1 = relLuminance(a);
  const L2 = relLuminance(b);
  const [hi, lo] = L1 >= L2 ? [L1, L2] : [L2, L1];
  return (hi + 0.05) / (lo + 0.05);
}

// ---------------------------------------------------------------------------
// OKLab / OKLCH — perceptual colour space
// ---------------------------------------------------------------------------

export function rgbToOklab({ r, g, b }) {
  const lr = srgbToLinear(r),
    lg = srgbToLinear(g),
    lb = srgbToLinear(b);
  const l = 0.4122214708 * lr + 0.5363325363 * lg + 0.0514459929 * lb;
  const m = 0.2119034982 * lr + 0.6806995451 * lg + 0.1073969566 * lb;
  const s = 0.0883024619 * lr + 0.2817188376 * lg + 0.6299787005 * lb;
  const l_ = Math.cbrt(l),
    m_ = Math.cbrt(m),
    s_ = Math.cbrt(s);
  return {
    L: 0.2104542553 * l_ + 0.793617785 * m_ - 0.0040720468 * s_,
    a: 1.9779984951 * l_ - 2.428592205 * m_ + 0.4505937099 * s_,
    b: 0.0259040371 * l_ + 0.7827717662 * m_ - 0.808675766 * s_,
  };
}

export function oklabToRgb({ L, a, b }) {
  const l_ = L + 0.3963377774 * a + 0.2158037573 * b;
  const m_ = L - 0.1055613458 * a - 0.0638541728 * b;
  const s_ = L - 0.0894841775 * a - 1.291485548 * b;
  const l = l_ * l_ * l_,
    m = m_ * m_ * m_,
    s = s_ * s_ * s_;
  const lr = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s;
  const lg = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s;
  const lb = -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s;
  const to = (v) =>
    (v <= 0.0031308 ? 12.92 * v : 1.055 * Math.pow(v, 1 / 2.4) - 0.055) * 255;
  return { r: to(lr), g: to(lg), b: to(lb) };
}

export function hexToOklch(hex) {
  const { L, a, b } = rgbToOklab(hexToRgb(hex));
  return { L, C: Math.sqrt(a * a + b * b), H: Math.atan2(b, a) };
}

function inGamut(rgb, eps = 0.5) {
  return (
    rgb.r >= -eps &&
    rgb.r <= 255 + eps &&
    rgb.g >= -eps &&
    rgb.g <= 255 + eps &&
    rgb.b >= -eps &&
    rgb.b <= 255 + eps
  );
}

export function oklchToRgb({ L, C, H }) {
  return oklabToRgb({ L, a: C * Math.cos(H), b: C * Math.sin(H) });
}

// Convert an OKLCH colour to hex, reducing chroma until it fits in sRGB so
// hue is preserved as far as the gamut allows.
export function oklchToHex({ L, C, H }) {
  let c = C;
  let rgb = oklchToRgb({ L, C: c, H });
  let guard = 0;
  while (!inGamut(rgb) && guard++ < 32) {
    c *= 0.9;
    rgb = oklchToRgb({ L, C: c, H });
  }
  return rgbToHex(rgb.r, rgb.g, rgb.b);
}

// Same hue & chroma, different perceptual lightness.
export function withLightness(hex, L) {
  const { C, H } = hexToOklch(hex);
  return oklchToHex({ L: Math.max(0, Math.min(1, L)), C, H });
}

export function darkenOklch(hex, dL) {
  return withLightness(hex, hexToOklch(hex).L - dL);
}

export function lightenOklch(hex, dL) {
  return withLightness(hex, hexToOklch(hex).L + dL);
}

// Highest OKLCH lightness at which `hex` (same hue/chroma) still reaches
// `minRatio` against white text.
function maxLightnessForWhite(hex, minRatio) {
  const { C, H } = hexToOklch(hex);
  const needY = 1.05 / minRatio - 0.05; // relative-luminance ceiling
  let lo = 0,
    hi = 1;
  for (let i = 0; i < 24; i++) {
    const mid = (lo + hi) / 2;
    if (relLuminance(oklchToHex({ L: mid, C, H })) <= needY) lo = mid;
    else hi = mid;
  }
  return lo;
}

// Auto-adjust a *fill* so white text meets `minRatio`. Only ever darkens, so
// the accent keeps its hue and stays recognisable.
export function ensureWhiteContrast(hex, minRatio = AA_TEXT) {
  const h = normalizeHex(hex) || "#000000";
  if (contrast(h, WHITE) >= minRatio) return h;
  const target = maxLightnessForWhite(h, minRatio);
  return withLightness(h, Math.min(hexToOklch(h).L, target));
}

// Step lightness in a direction until the colour meets `ratio` against
// `surface`; returns the closest value reached.
function tuneContrast(hex, surface, ratio, dir) {
  const start = hexToOklch(hex).L;
  let best = hex;
  for (let i = 0; i <= 100; i++) {
    const l = Math.max(0, Math.min(1, start + (dir * i) / 100));
    best = withLightness(hex, l);
    if (contrast(best, surface) >= ratio) return best;
    if (l <= 0 || l >= 1) break;
  }
  return best;
}

// ---------------------------------------------------------------------------
// HSL (legacy ink behaviour — kept byte-compatible with the old lighten())
// ---------------------------------------------------------------------------

export function hexToHsl(hex) {
  const { r, g, b } = hexToRgb(hex);
  const rr = r / 255,
    gg = g / 255,
    bb = b / 255;
  const max = Math.max(rr, gg, bb),
    min = Math.min(rr, gg, bb);
  let h = 0,
    s = 0;
  const l = (max + min) / 2;
  if (max !== min) {
    const d = max - min;
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
    switch (max) {
      case rr:
        h = ((gg - bb) / d + (gg < bb ? 6 : 0)) / 6;
        break;
      case gg:
        h = ((bb - rr) / d + 2) / 6;
        break;
      case bb:
        h = ((rr - gg) / d + 4) / 6;
        break;
    }
  }
  return { h: h * 360, s, l };
}

export function hslToHex(h, s, l) {
  h = ((h % 360) + 360) % 360 / 360;
  const hue2rgb = (p, q, t) => {
    if (t < 0) t += 1;
    if (t > 1) t -= 1;
    if (t < 1 / 6) return p + (q - p) * 6 * t;
    if (t < 1 / 2) return q;
    if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6;
    return p;
  };
  if (s === 0) {
    const v = Math.round(l * 255);
    return rgbToHex(v, v, v);
  }
  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;
  return rgbToHex(
    hue2rgb(p, q, h + 1 / 3) * 255,
    hue2rgb(p, q, h) * 255,
    hue2rgb(p, q, h - 1 / 3) * 255,
  );
}

export function darkenHsl(hex, pct) {
  const { h, s, l } = hexToHsl(hex);
  return hslToHex(h, s, Math.max(0, l - pct / 100));
}

export function lightenHsl(hex, pct) {
  const { h, s, l } = hexToHsl(hex);
  return hslToHex(h, s, Math.min(1, l + pct / 100));
}

// ---------------------------------------------------------------------------
// The single source of truth for accent roles
// ---------------------------------------------------------------------------

/**
 * Derive every accent token from the one user-chosen colour.
 * @param {string} hex   the raw accent the user picked
 * @param {"light"|"dark"} mode
 * @returns {{ink:string, inkHover:string, fill:string, fillHover:string,
 *            onAccent:string, soft:string, border:string, print:string}}
 */
export function deriveAccent(hex, mode = "light") {
  const base = normalizeHex(hex) || "#0288d1";
  const dark = mode === "dark";
  const surface = dark ? DARK_SURFACE : LIGHT_SURFACE;

  // Ink — legible accent text / icon / border on the surface.
  // Preserve the historical dark-mode lift, then guarantee AA.
  let ink = dark ? lightenHsl(base, 30) : base;
  if (contrast(ink, surface) < AA_TEXT) {
    ink = tuneContrast(ink, surface, AA_TEXT, dark ? 1 : -1);
  }

  // Fill — solid accent background behind white text. Auto-adjusted so white
  // text is always legible; never lightened.
  const fill = ensureWhiteContrast(base, AA_TEXT);
  const fillHover = dark
    ? tuneContrast(lightenOklch(fill, 0.05), WHITE, AA_TEXT, -1)
    : darkenOklch(fill, 0.05);

  return {
    ink,
    inkHover: dark ? lightenOklch(ink, 0.06) : darkenOklch(ink, 0.06),
    fill,
    fillHover,
    onAccent: WHITE,
    soft: rgba(ink, dark ? 0.15 : 0.1),
    border: rgba(ink, dark ? 0.4 : 0.3),
    print: base,
  };
}
