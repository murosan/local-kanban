import { describe, expect, it } from "vitest";
import { PRESET_THEMES } from "../constants/themePresets";
import {
	applyThemeToDocumentRoot,
	CUSTOM_THEME_PROPERTIES,
	deriveCustomThemeVariables,
	getRelativeLuminance,
	parseHexColor,
	type ThemeRootElement,
} from "./customTheme";

function createMockRoot(): {
	root: ThemeRootElement;
	attributes: Map<string, string>;
	styles: Map<string, string>;
} {
	const attributes = new Map<string, string>();
	const styles = new Map<string, string>();
	const root: ThemeRootElement = {
		setAttribute: (name, value) => {
			attributes.set(name, value);
		},
		removeAttribute: (name) => {
			attributes.delete(name);
		},
		style: {
			setProperty: (property, value) => {
				if (value === null) {
					styles.delete(property);
				} else {
					styles.set(property, value);
				}
			},
			removeProperty: (property) => {
				const prev = styles.get(property) ?? "";
				styles.delete(property);
				return prev;
			},
		},
	};
	return { root, attributes, styles };
}

function expectParsedHex(value: string) {
	const rgb = parseHexColor(value);
	expect(rgb).not.toBeNull();
	if (!rgb) {
		throw new Error(`Expected valid hex color, got: ${value}`);
	}
	return rgb;
}

describe("customTheme", () => {
	it("parses both 3-digit and 6-digit hex colors and rejects invalid values", () => {
		expect(parseHexColor("#fff")).toEqual({ r: 255, g: 255, b: 255 });
		expect(parseHexColor(" #0f172a ")).toEqual({ r: 15, g: 23, b: 42 });
		expect(parseHexColor("invalid")).toBeNull();
		expect(parseHexColor("")).toBeNull();
		expect(parseHexColor(undefined)).toBeNull();
	});

	it("derives light color-scheme and light-appropriate surfaces for bright custom themes", () => {
		const vars = deriveCustomThemeVariables({
			name: "custom",
			primaryBg: "#f8fafc",
			cardBg: "#ffffff",
			accentColor: "#2563eb",
			textColor: "#0f172a",
		});

		expect(vars["color-scheme"]).toBe("light");
		expect(vars["--bg-primary"]).toBe("#f8fafc");
		expect(vars["--bg-card"]).toBe("#ffffff");
		expect(vars["--accent-color"]).toBe("#2563eb");
		expect(vars["--text-primary"]).toBe("#0f172a");

		const surfaceRgb = expectParsedHex(vars["--bg-surface"]);
		const modalRgb = expectParsedHex(vars["--modal-bg"]);
		const inputRgb = expectParsedHex(vars["--bg-input"]);
		expect(getRelativeLuminance(surfaceRgb)).toBeGreaterThan(0.8);
		expect(getRelativeLuminance(modalRgb)).toBeGreaterThan(0.8);
		expect(getRelativeLuminance(inputRgb)).toBeGreaterThan(0.75);
		expect(vars["--border-color"]).toBe("rgba(15, 23, 42, 0.22)");
		expect(vars["--card-shadow-hover"]).toContain("rgba(37, 99, 235, 0.22)");
	});

	it("derives dark color-scheme and dark-appropriate surfaces for dark custom themes", () => {
		const vars = deriveCustomThemeVariables({
			name: "custom",
			primaryBg: "#121826",
			cardBg: "#1e293b",
			accentColor: "#10b981",
			textColor: "#f1f5f9",
		});

		expect(vars["color-scheme"]).toBe("dark");
		const surfaceRgb = expectParsedHex(vars["--bg-surface"]);
		const modalRgb = expectParsedHex(vars["--modal-bg"]);
		const inputRgb = expectParsedHex(vars["--bg-input"]);
		expect(getRelativeLuminance(surfaceRgb)).toBeLessThan(0.1);
		expect(getRelativeLuminance(modalRgb)).toBeLessThan(0.1);
		expect(getRelativeLuminance(inputRgb)).toBeLessThan(0.1);
		expect(vars["--border-color"]).toBe("rgba(241, 245, 249, 0.16)");
		expect(vars["--card-shadow-hover"]).toContain("rgba(16, 185, 129, 0.35)");
	});

	it("maintains visible surface separation when primaryBg and cardBg are identical", () => {
		const lightVars = deriveCustomThemeVariables({
			name: "custom",
			primaryBg: "#ffffff",
			cardBg: "#ffffff",
			accentColor: "#2563eb",
			textColor: "#111827",
		});
		expect(lightVars["--bg-surface"]).not.toBe("#ffffff");
		expect(lightVars["--bg-input"]).not.toBe("#ffffff");

		const darkVars = deriveCustomThemeVariables({
			name: "custom",
			primaryBg: "#000000",
			cardBg: "#000000",
			accentColor: "#3b82f6",
			textColor: "#ffffff",
		});
		expect(darkVars["--bg-surface"]).not.toBe("#000000");
		expect(darkVars["--bg-input"]).not.toBe("#000000");
	});

	it("classifies all preset themes with the expected color-scheme", () => {
		const expectedLightIds = new Set([
			"light-clean",
			"dim-light",
			"warm-paper",
		]);
		for (const preset of PRESET_THEMES) {
			const vars = deriveCustomThemeVariables({
				name: "custom",
				primaryBg: preset.primaryBg,
				cardBg: preset.cardBg,
				accentColor: preset.accentColor,
				textColor: preset.textColor,
			});
			expect(vars["color-scheme"]).toBe(
				expectedLightIds.has(preset.id) ? "light" : "dark",
			);
		}
	});

	it("sets all derived CSS properties on custom theme and clears them when switching back to a preset or dark", () => {
		const { root, attributes, styles } = createMockRoot();

		applyThemeToDocumentRoot(root, {
			name: "custom",
			primaryBg: "#fbf9f5",
			cardBg: "#f3efe6",
			accentColor: "#d97706",
			textColor: "#292524",
		});

		expect(attributes.get("data-theme")).toBe("custom");
		for (const prop of CUSTOM_THEME_PROPERTIES) {
			expect(styles.has(prop)).toBe(true);
		}

		applyThemeToDocumentRoot(root, { name: "nord" });
		expect(attributes.get("data-theme")).toBe("nord");
		expect(styles.size).toBe(0);

		applyThemeToDocumentRoot(root, {
			name: "custom",
			primaryBg: "#111111",
			cardBg: "#222222",
			accentColor: "#ff0000",
			textColor: "#eeeeee",
		});
		expect(styles.size).toBe(CUSTOM_THEME_PROPERTIES.length);

		applyThemeToDocumentRoot(root, { name: "dark" });
		expect(attributes.has("data-theme")).toBe(false);
		expect(styles.size).toBe(0);
	});
});
