import { describe, expect, it } from "vitest";
import {
	escapeHtml,
	highlightCodeBlock,
	sanitizeMarkdownUrl,
} from "./markdownPreview";

describe("markdownPreview utilities", () => {
	describe("escapeHtml", () => {
		it("escapes HTML special characters", () => {
			expect(escapeHtml(`<script>alert("x" & 'y')</script>`)).toBe(
				"&lt;script&gt;alert(&quot;x&quot; &amp; &#39;y&#39;)&lt;/script&gt;",
			);
		});
	});

	describe("sanitizeMarkdownUrl", () => {
		it("allows standard http/https, custom app schemes, and relative URLs", () => {
			expect(sanitizeMarkdownUrl("  https://example.com/a?b=1  ")).toBe(
				"https://example.com/a?b=1",
			);
			expect(sanitizeMarkdownUrl("/cards/123")).toBe("/cards/123");
			expect(sanitizeMarkdownUrl("docs/a:b")).toBe("docs/a:b");
			expect(sanitizeMarkdownUrl("?q=javascript:1")).toBe("?q=javascript:1");
			expect(sanitizeMarkdownUrl("vscode://file/Users/test/a.md")).toBe(
				"vscode://file/Users/test/a.md",
			);
		});

		it("blocks javascript, vbscript, file, and svg/html data URIs", () => {
			expect(sanitizeMarkdownUrl("javascript:alert(1)")).toBe("");
			expect(sanitizeMarkdownUrl("  java\tscript:alert(1)")).toBe("");
			expect(sanitizeMarkdownUrl("vbscript:msgbox(1)")).toBe("");
			expect(sanitizeMarkdownUrl("file:///etc/passwd")).toBe("");
			expect(
				sanitizeMarkdownUrl(
					"data:image/svg+xml;base64,PHN2ZyBvbmxvYWQ9YWxlcnQoMSk+PC9zdmc+",
				),
			).toBe("");
			expect(
				sanitizeMarkdownUrl("data:text/html,<script>alert(1)</script>"),
			).toBe("");
		});

		it("allows safe raster image data URIs for img src and blocks them on links", () => {
			const png = "data:image/png;base64,iVBORw0KGgo=";
			expect(sanitizeMarkdownUrl(png)).toBe(png);
			expect(sanitizeMarkdownUrl(png, "src")).toBe(png);
			expect(sanitizeMarkdownUrl(png, "href")).toBe("");
		});
	});

	describe("highlightCodeBlock", () => {
		it("highlights known languages and escapes HTML tags", () => {
			const html = highlightCodeBlock(
				"const x = '<img onerror=alert(1)>';",
				"javascript",
			);
			expect(html).not.toContain("<img");
			expect(html).toContain("&lt;img");
		});

		it("escapes HTML without highlighting for unknown or plain text languages", () => {
			const html = highlightCodeBlock(
				"return <script>alert(1)</script>",
				"text",
			);
			expect(html).toBe("return &lt;script&gt;alert(1)&lt;/script&gt;");
		});

		it("ignores prototype and Prism helper method names as languages", () => {
			for (const invalidLang of [
				"extend",
				"insertBefore",
				"DFS",
				"constructor",
				"toString",
			]) {
				const html = highlightCodeBlock("<b>safe</b>", invalidLang);
				expect(html).toBe("&lt;b&gt;safe&lt;/b&gt;");
			}
		});
	});
});
