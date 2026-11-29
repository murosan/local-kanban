import type { ThemeConfig } from "../types/task";

export interface RgbColor {
	r: number;
	g: number;
	b: number;
}

export interface CustomThemeVariables {
	"color-scheme": "dark" | "light";
	"--bg-primary": string;
	"--bg-surface": string;
	"--bg-card": string;
	"--bg-input": string;
	"--accent-color": string;
	"--text-primary": string;
	"--text-secondary": string;
	"--text-muted": string;
	"--border-color": string;
	"--modal-bg": string;
	"--card-shadow-hover": string;
}

export interface ThemeRootElement {
	setAttribute: (name: string, value: string) => void;
	removeAttribute: (name: string) => void;
	style: {
		setProperty: (property: string, value: string | null) => void;
		removeProperty: (property: string) => string;
	};
}

export const DEFAULT_CUSTOM_THEME_COLORS = {
	primaryBg: "#0b0f19",
	cardBg: "#1f293d",
	accentColor: "#3b82f6",
	textColor: "#f8fafc",
} as const;

export const CUSTOM_THEME_PROPERTIES: ReadonlyArray<
	keyof CustomThemeVariables
> = [
	"color-scheme",
	"--bg-primary",
	"--bg-surface",
	"--bg-card",
	"--bg-input",
	"--accent-color",
	"--text-primary",
	"--text-secondary",
	"--text-muted",
	"--border-color",
	"--modal-bg",
	"--card-shadow-hover",
];

const WHITE: RgbColor = { r: 255, g: 255, b: 255 };
const BLACK: RgbColor = { r: 0, g: 0, b: 0 };

export function parseHexColor(value?: string): RgbColor | null {
	if (!value) return null;
	const trimmed = value.trim();
	const shortMatch = /^#([0-9a-fA-F]{3})$/.exec(trimmed);
	if (shortMatch) {
		const [r, g, b] = shortMatch[1].split("");
		return {
			r: Number.parseInt(r + r, 16),
			g: Number.parseInt(g + g, 16),
			b: Number.parseInt(b + b, 16),
		};
	}
	const fullMatch = /^#([0-9a-fA-F]{6})$/.exec(trimmed);
	if (fullMatch) {
		const hex = fullMatch[1];
		return {
			r: Number.parseInt(hex.slice(0, 2), 16),
			g: Number.parseInt(hex.slice(2, 4), 16),
			b: Number.parseInt(hex.slice(4, 6), 16),
		};
	}
	return null;
}

function clampByte(value: number): number {
	return Math.max(0, Math.min(255, Math.round(value)));
}

export function rgbToHex({ r, g, b }: RgbColor): string {
	const toHex = (n: number) => clampByte(n).toString(16).padStart(2, "0");
	return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

export function rgbToRgba({ r, g, b }: RgbColor, alpha: number): string {
	return `rgba(${clampByte(r)}, ${clampByte(g)}, ${clampByte(b)}, ${alpha})`;
}

export function mixColors(
	colorA: RgbColor,
	colorB: RgbColor,
	weightB: number,
): RgbColor {
	const w = Math.max(0, Math.min(1, weightB));
	const inv = 1 - w;
	return {
		r: clampByte(colorA.r * inv + colorB.r * w),
		g: clampByte(colorA.g * inv + colorB.g * w),
		b: clampByte(colorA.b * inv + colorB.b * w),
	};
}

function colorDistance(colorA: RgbColor, colorB: RgbColor): number {
	const dr = colorA.r - colorB.r;
	const dg = colorA.g - colorB.g;
	const db = colorA.b - colorB.b;
	return Math.sqrt(dr * dr + dg * dg + db * db);
}

/**
 * WCAG 2.1 relative luminance in [0, 1].
 */
export function getRelativeLuminance({ r, g, b }: RgbColor): number {
	const linearize = (channel: number) => {
		const s = clampByte(channel) / 255;
		return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
	};
	return 0.2126 * linearize(r) + 0.7152 * linearize(g) + 0.0722 * linearize(b);
}

function resolveRgb(value: string | undefined, fallbackHex: string): RgbColor {
	return (
		parseHexColor(value) ?? parseHexColor(fallbackHex) ?? { r: 0, g: 0, b: 0 }
	);
}

/**
 * Derives the full set of CSS custom properties for a custom theme from the 4 user-chosen colors.
 */
export function deriveCustomThemeVariables(
	theme: ThemeConfig,
): CustomThemeVariables {
	const primaryRgb = resolveRgb(
		theme.primaryBg,
		DEFAULT_CUSTOM_THEME_COLORS.primaryBg,
	);
	const cardRgb = resolveRgb(theme.cardBg, DEFAULT_CUSTOM_THEME_COLORS.cardBg);
	const accentRgb = resolveRgb(
		theme.accentColor,
		DEFAULT_CUSTOM_THEME_COLORS.accentColor,
	);
	const textRgb = resolveRgb(
		theme.textColor,
		DEFAULT_CUSTOM_THEME_COLORS.textColor,
	);

	const primaryLum = getRelativeLuminance(primaryRgb);
	const cardLum = getRelativeLuminance(cardRgb);
	const effectiveBgLum = primaryLum * 0.6 + cardLum * 0.4;
	const isLight = effectiveBgLum >= 0.35;

	const bgDistance = colorDistance(primaryRgb, cardRgb);
	const surfaceRgb =
		bgDistance >= 16
			? mixColors(primaryRgb, cardRgb, 0.45)
			: isLight
				? mixColors(primaryRgb, BLACK, 0.04)
				: mixColors(primaryRgb, WHITE, 0.06);

	const modalRgb =
		bgDistance >= 16
			? mixColors(primaryRgb, cardRgb, 0.55)
			: isLight
				? mixColors(primaryRgb, BLACK, 0.02)
				: mixColors(primaryRgb, WHITE, 0.08);

	let inputRgb: RgbColor;
	if (isLight) {
		inputRgb =
			cardLum >= 0.7
				? mixColors(cardRgb, BLACK, 0.05)
				: mixColors(cardRgb, WHITE, 0.3);
	} else {
		inputRgb =
			primaryLum <= 0.015
				? mixColors(primaryRgb, WHITE, 0.07)
				: mixColors(primaryRgb, BLACK, 0.22);
	}

	const textSecondaryRgb = mixColors(textRgb, surfaceRgb, 0.32);
	const textMutedRgb = mixColors(textRgb, surfaceRgb, 0.5);
	const borderColor = rgbToRgba(textRgb, isLight ? 0.22 : 0.16);
	const cardShadowHover = isLight
		? `0 6px 16px -2px ${rgbToRgba(accentRgb, 0.22)}, 0 2px 4px -1px rgba(0, 0, 0, 0.06)`
		: `0 4px 20px -2px ${rgbToRgba(accentRgb, 0.35)}`;

	return {
		"color-scheme": isLight ? "light" : "dark",
		"--bg-primary": rgbToHex(primaryRgb),
		"--bg-surface": rgbToHex(surfaceRgb),
		"--bg-card": rgbToHex(cardRgb),
		"--bg-input": rgbToHex(inputRgb),
		"--accent-color": rgbToHex(accentRgb),
		"--text-primary": rgbToHex(textRgb),
		"--text-secondary": rgbToHex(textSecondaryRgb),
		"--text-muted": rgbToHex(textMutedRgb),
		"--border-color": borderColor,
		"--modal-bg": rgbToHex(modalRgb),
		"--card-shadow-hover": cardShadowHover,
	};
}

export function clearCustomThemeProperties(root: ThemeRootElement): void {
	for (const prop of CUSTOM_THEME_PROPERTIES) {
		root.style.removeProperty(prop);
	}
}

export function applyThemeToDocumentRoot(
	root: ThemeRootElement,
	theme?: ThemeConfig,
): void {
	if (!theme || theme.name === "dark") {
		root.removeAttribute("data-theme");
		clearCustomThemeProperties(root);
		return;
	}

	if (theme.name === "custom") {
		root.setAttribute("data-theme", "custom");
		const variables = deriveCustomThemeVariables(theme);
		for (const prop of CUSTOM_THEME_PROPERTIES) {
			root.style.setProperty(prop, variables[prop]);
		}
		return;
	}

	root.setAttribute("data-theme", theme.name);
	clearCustomThemeProperties(root);
}
