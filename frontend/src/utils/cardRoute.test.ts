import { afterEach, describe, expect, it, vi } from "vitest";
import {
	buildCardPath,
	DEFAULT_DOCUMENT_TITLE,
	formatDocumentTitle,
	navigateToBoard,
	navigateToCard,
	parseCardIdFromPathname,
} from "./cardRoute";

describe("cardRoute", () => {
	describe("parseCardIdFromPathname", () => {
		it("extracts card ID from /cards/:id", () => {
			expect(parseCardIdFromPathname("/cards/20261128_111249_3cff7016")).toBe(
				"20261128_111249_3cff7016",
			);
		});

		it("supports optional trailing slash", () => {
			expect(parseCardIdFromPathname("/cards/20261128_111249_3cff7016/")).toBe(
				"20261128_111249_3cff7016",
			);
		});

		it("decodes percent-encoded card IDs", () => {
			expect(parseCardIdFromPathname("/cards/card%201%2B2")).toBe("card 1+2");
		});

		it("returns null for non-card or malformed paths", () => {
			expect(parseCardIdFromPathname("/")).toBeNull();
			expect(parseCardIdFromPathname("/items/123")).toBeNull();
			expect(parseCardIdFromPathname("/cards")).toBeNull();
			expect(parseCardIdFromPathname("/cards/")).toBeNull();
			expect(parseCardIdFromPathname("/cards/a/b")).toBeNull();
			expect(parseCardIdFromPathname("/cards/%20")).toBeNull();
			expect(parseCardIdFromPathname("/cards/%E0%A4%A")).toBeNull();
		});
	});

	describe("buildCardPath", () => {
		it("builds /cards/:id path with URL encoding", () => {
			expect(buildCardPath("20261128_111249_3cff7016")).toBe(
				"/cards/20261128_111249_3cff7016",
			);
			expect(buildCardPath("card 1/2")).toBe("/cards/card%201%2F2");
		});
	});

	describe("formatDocumentTitle", () => {
		it("formats title with card name when provided", () => {
			expect(formatDocumentTitle("認証機能を実装")).toBe(
				"認証機能を実装 - LocalKanban",
			);
			expect(formatDocumentTitle("  Trimmed Title  ")).toBe(
				"Trimmed Title - LocalKanban",
			);
		});

		it("returns default document title when card title is empty or missing", () => {
			expect(formatDocumentTitle(null)).toBe(DEFAULT_DOCUMENT_TITLE);
			expect(formatDocumentTitle(undefined)).toBe(DEFAULT_DOCUMENT_TITLE);
			expect(formatDocumentTitle("")).toBe(DEFAULT_DOCUMENT_TITLE);
			expect(formatDocumentTitle("   ")).toBe(DEFAULT_DOCUMENT_TITLE);
		});
	});

	describe("history navigation helpers", () => {
		const originalWindow = globalThis.window;

		afterEach(() => {
			if (originalWindow === undefined) {
				Reflect.deleteProperty(globalThis, "window");
			} else {
				vi.stubGlobal("window", originalWindow);
			}
		});

		const stubWindowLocation = (pathname: string, search = "", hash = "") => {
			const pushState = vi.fn();
			const replaceState = vi.fn();
			vi.stubGlobal("window", {
				location: { pathname, search, hash },
				history: { pushState, replaceState },
			});
			return { pushState, replaceState };
		};

		it("pushes /cards/:id when navigating to a card", () => {
			const { pushState, replaceState } = stubWindowLocation("/");
			navigateToCard("abc_123");
			expect(pushState).toHaveBeenCalledWith(null, "", "/cards/abc_123");
			expect(replaceState).not.toHaveBeenCalled();
		});

		it("replaces history state when replace option is true", () => {
			const { pushState, replaceState } = stubWindowLocation("/");
			navigateToCard("abc_123", { replace: true });
			expect(replaceState).toHaveBeenCalledWith(null, "", "/cards/abc_123");
			expect(pushState).not.toHaveBeenCalled();
		});

		it("skips history update if already on the target card URL", () => {
			const { pushState, replaceState } = stubWindowLocation("/cards/abc_123");
			navigateToCard("abc_123");
			expect(pushState).not.toHaveBeenCalled();
			expect(replaceState).not.toHaveBeenCalled();
		});

		it("navigates back to board root /", () => {
			const { pushState, replaceState } = stubWindowLocation("/cards/abc_123");
			navigateToBoard();
			expect(pushState).toHaveBeenCalledWith(null, "", "/");
			expect(replaceState).not.toHaveBeenCalled();
		});

		it("replaces with / when replace option is true", () => {
			const { pushState, replaceState } = stubWindowLocation("/cards/missing");
			navigateToBoard({ replace: true });
			expect(replaceState).toHaveBeenCalledWith(null, "", "/");
			expect(pushState).not.toHaveBeenCalled();
		});

		it("skips history update if already on /", () => {
			const { pushState, replaceState } = stubWindowLocation("/");
			navigateToBoard();
			expect(pushState).not.toHaveBeenCalled();
			expect(replaceState).not.toHaveBeenCalled();
		});
	});
});
