// Nara Clipper design tokens — dibangkitkan dari tokens.json. Jangan diedit manual.
export type ThemeMode = "dark" | "light";

export const colors = {
  bg: { dark: "#0B0B0C", light: "#F2F1EC" },
  surface: { dark: "#17181A", light: "#FFFFFF" },
  surface2: { dark: "#1F2023", light: "#EAE9E3" },
  surface3: { dark: "#2A2B2E", light: "#E0DFD8" },
  line: { dark: "#232427", light: "#E6E5DF" },
  toggleOff: { dark: "#3A3B3F", light: "#CFCEC7" },
  text: { dark: "#F4F4F2", light: "#141416" },
  textMuted: { dark: "#9A9AA0", light: "#5E5E64" },
  textFaint: { dark: "#6C6C72", light: "#77777D" },
  ink: { dark: "#F4F4F2", light: "#141416" },
  onInk: { dark: "#0B0B0C", light: "#FFFFFF" },
  hatchA: { dark: "#2A2B2E", light: "#E1E0D9" },
  hatchB: { dark: "#1B1C1E", light: "#F0EFEA" },
  mint: { dark: "#42F5C8", light: "#42F5C8" },
  onMint: { dark: "#0B0B0C", light: "#0B0B0C" },
  mintText: { dark: "#42F5C8", light: "#087A5E" },
  mintHover: { dark: "#9DFBE3", light: "#0A6B53" },
  mintGraphic: { dark: "#42F5C8", light: "#0FB98E" },
  mintTint: { dark: "#13342C", light: "#D6F7EC" },
  coralText: { dark: "#FF6B5B", light: "#B5371F" },
  coralGraphic: { dark: "#FF6B5B", light: "#E5604B" },
  coralTint: { dark: "#2A1F1D", light: "#FFE7E2" },
  lilacText: { dark: "#B9A8FF", light: "#5A3ECF" },
  lilacGraphic: { dark: "#B9A8FF", light: "#8C74F0" },
  lilacTint: { dark: "#1E1B2A", light: "#ECE8FF" },
  videoFrame: { dark: "#0B0B0C", light: "#0B0B0C" },
  videoPlaceholder: { dark: "#2E2F33", light: "#E0DFD8" },
} as const;

export const cssVar = {
  bg: "var(--nc-bg)",
  surface: "var(--nc-surface)",
  surface2: "var(--nc-surface-2)",
  surface3: "var(--nc-surface-3)",
  line: "var(--nc-line)",
  toggleOff: "var(--nc-toggle-off)",
  text: "var(--nc-text)",
  textMuted: "var(--nc-text-muted)",
  textFaint: "var(--nc-text-faint)",
  ink: "var(--nc-ink)",
  onInk: "var(--nc-on-ink)",
  hatchA: "var(--nc-hatch-a)",
  hatchB: "var(--nc-hatch-b)",
  mint: "var(--nc-mint)",
  onMint: "var(--nc-on-mint)",
  mintText: "var(--nc-mint-text)",
  mintHover: "var(--nc-mint-hover)",
  mintGraphic: "var(--nc-mint-graphic)",
  mintTint: "var(--nc-mint-tint)",
  coralText: "var(--nc-coral-text)",
  coralGraphic: "var(--nc-coral-graphic)",
  coralTint: "var(--nc-coral-tint)",
  lilacText: "var(--nc-lilac-text)",
  lilacGraphic: "var(--nc-lilac-graphic)",
  lilacTint: "var(--nc-lilac-tint)",
  videoFrame: "var(--nc-video-frame)",
  videoPlaceholder: "var(--nc-video-placeholder)",
} as const;

export const radius = {"xs": "6px", "sm": "12px", "md": "16px", "lg": "20px", "xl": "22px", "card": "28px", "hero": "32px", "pill": "999px"} as const;
export const space = {"1": "4px", "2": "8px", "3": "12px", "4": "16px", "5": "20px", "6": "24px", "7": "28px", "8": "32px", "10": "40px", "12": "48px"} as const;
export const font = {"display": "Outfit, Inter, system-ui, sans-serif", "text": "Inter, system-ui, sans-serif", "mono": "ui-monospace, Menlo, Consolas, monospace"} as const;
export const type = {
  "display": {
    "size": "60px",
    "lineHeight": "1.02",
    "weight": 700,
    "font": "display",
    "tracking": "-0.02em"
  },
  "h1": {
    "size": "36px",
    "lineHeight": "1.1",
    "weight": 700,
    "font": "display",
    "tracking": "-0.02em"
  },
  "h2": {
    "size": "24px",
    "lineHeight": "1.2",
    "weight": 700,
    "font": "display",
    "tracking": "-0.02em"
  },
  "stat-xl": {
    "size": "56px",
    "lineHeight": "1",
    "weight": 700,
    "font": "display",
    "tracking": "-0.02em"
  },
  "stat": {
    "size": "30px",
    "lineHeight": "1.1",
    "weight": 700,
    "font": "display",
    "tracking": "-0.02em"
  },
  "title": {
    "size": "16px",
    "lineHeight": "1.35",
    "weight": 600,
    "font": "text",
    "tracking": "0"
  },
  "body": {
    "size": "14.5px",
    "lineHeight": "1.55",
    "weight": 400,
    "font": "text",
    "tracking": "0"
  },
  "body-sm": {
    "size": "13px",
    "lineHeight": "1.5",
    "weight": 400,
    "font": "text",
    "tracking": "0"
  },
  "caption": {
    "size": "12px",
    "lineHeight": "1.45",
    "weight": 500,
    "font": "text",
    "tracking": "0"
  },
  "label": {
    "size": "12px",
    "lineHeight": "1.3",
    "weight": 600,
    "font": "text",
    "tracking": "0.06em"
  },
  "button": {
    "size": "14px",
    "lineHeight": "1",
    "weight": 600,
    "font": "text",
    "tracking": "0"
  },
  "tag": {
    "size": "11.5px",
    "lineHeight": "1.3",
    "weight": 600,
    "font": "text",
    "tracking": "0"
  }
} as const;

export function applyTheme(mode: ThemeMode, root: HTMLElement = document.documentElement): void {
  root.dataset.theme = mode;
}
