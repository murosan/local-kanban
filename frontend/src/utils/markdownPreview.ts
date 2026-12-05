import Prism from "prismjs";
import "prismjs/components/prism-go";
import "prismjs/components/prism-javascript";
import "prismjs/components/prism-typescript";
import "prismjs/components/prism-jsx";
import "prismjs/components/prism-tsx";
import "prismjs/components/prism-python";
import "prismjs/components/prism-css";
import "prismjs/components/prism-json";
import "prismjs/components/prism-bash";
import "prismjs/components/prism-sql";
import "prismjs/components/prism-markdown";
import "prismjs/components/prism-yaml";

export function escapeHtml(str: string): string {
	return str
		.replace(/&/g, "&amp;")
		.replace(/</g, "&lt;")
		.replace(/>/g, "&gt;")
		.replace(/"/g, "&quot;")
		.replace(/'/g, "&#39;");
}

export function sanitizeMarkdownUrl(url: string, key?: string): string {
	if (!url) return "";
	const trimmed = url.trim();
	if (!trimmed) return "";
	const sanitized = trimmed.replace(
		// biome-ignore lint/suspicious/noControlCharactersInRegex: strip control characters for URL protocol sanitization
		/[\u0000-\u0020\u007F-\u009F]/g,
		"",
	);
	const colonIndex = sanitized.indexOf(":");
	if (colonIndex !== -1) {
		const beforeColon = sanitized.slice(0, colonIndex);
		// Only treat as a URL scheme when ':' appears before path/query/fragment delimiters
		if (!/[/?#]/.test(beforeColon)) {
			const protocol = beforeColon.toLowerCase();
			if (
				protocol === "javascript" ||
				protocol === "vbscript" ||
				protocol === "file"
			) {
				return "";
			}
			if (protocol === "data") {
				if (key !== undefined && key !== "src") {
					return "";
				}
				if (!/^data:image\/(png|jpg|jpeg|gif|webp);/i.test(sanitized)) {
					return "";
				}
			}
		}
	}
	return trimmed;
}

export function highlightCodeBlock(code: string, language: string): string {
	const normalizedLang = (language || "").toLowerCase();
	if (!normalizedLang || !Object.hasOwn(Prism.languages, normalizedLang)) {
		return escapeHtml(code);
	}
	const grammar = Prism.languages[normalizedLang];
	if (
		!grammar ||
		typeof grammar !== "object" ||
		Object.keys(grammar).length === 0
	) {
		return escapeHtml(code);
	}
	try {
		return Prism.highlight(code, grammar, normalizedLang);
	} catch {
		return escapeHtml(code);
	}
}
