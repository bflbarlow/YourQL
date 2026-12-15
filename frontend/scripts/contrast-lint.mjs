// ============================================================================
// contrast-lint.mjs — guardrail for the accent system.
//
// For every built-in preset (and a few pathological custom colours) × both
// themes, assert the derived accent tokens meet WCAG AA:
//
//   • on-accent text on the solid fill      ≥ 4.5:1
//   • ink (text/icon/border) on its surface  ≥ 4.5:1
//
// Run with:  npm run contrast
// Exits non-zero on any regression, so it can gate CI.
// ============================================================================
import { deriveAccent, contrast, AA_TEXT } from "../src/lib/color.js";

// Keep in sync with accentPresets in components/settings/tabs/GeneralTab.svelte
const PRESETS = [
  { hex: "#0288d1", name: "Blue" },
  { hex: "#388e3c", name: "Green" },
  { hex: "#f57c00", name: "Orange" },
  { hex: "#7b1fa2", name: "Purple" },
  { hex: "#c62828", name: "Red" },
  { hex: "#00695c", name: "Teal" },
];

// Pathological custom colours the user could type in.
const CUSTOM = [
  { hex: "#ffd400", name: "Lemon (very light)" },
  { hex: "#ffc0cb", name: "Pink (pastel)" },
  { hex: "#111113", name: "Near-black" },
  { hex: "#00ffe0", name: "Neon cyan" },
  { hex: "#808080", name: "Grey" },
];

const SURFACE = { light: "#ffffff", dark: "#303030" };
const MODES = ["light", "dark"];

let failures = 0;
const pad = (s, n) => String(s).padEnd(n);

console.log(
  pad("preset", 22) +
    pad("mode", 6) +
    pad("fill", 9) +
    pad("on-fill", 8) +
    pad("fill-hover", 11) +
    pad("ink", 9) +
    pad("ink/surface", 12) +
    "status",
);
console.log("-".repeat(90));

for (const { hex, name } of [...PRESETS, ...CUSTOM]) {
  for (const mode of MODES) {
    const t = deriveAccent(hex, mode);
    const onFill = contrast(t.onAccent, t.fill);
    const onFillHover = contrast(t.onAccent, t.fillHover);
    const inkOnSurface = contrast(t.ink, SURFACE[mode]);

    const ok =
      onFill >= AA_TEXT && onFillHover >= AA_TEXT && inkOnSurface >= AA_TEXT;
    if (!ok) failures++;

    console.log(
      pad(name, 22) +
        pad(mode, 6) +
        pad(t.fill, 9) +
        pad(onFill.toFixed(2), 8) +
        pad(onFillHover.toFixed(2), 11) +
        pad(t.ink, 9) +
        pad(inkOnSurface.toFixed(2), 12) +
        (ok ? "PASS" : "FAIL"),
    );
  }
}

console.log("-".repeat(90));
if (failures) {
  console.error(`${failures} contrast check(s) FAILED (need ≥ ${AA_TEXT}:1).`);
  process.exit(1);
}
console.log("All accent × theme contrast checks pass.");
