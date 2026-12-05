import { describe, expect, it } from "vitest";
import {
	toggleChecklistCheckboxAtLine,
	toggleChecklistCheckboxInLine,
} from "./markdownChecklist";

describe("markdownItem utilities", () => {
	describe("toggleChecklistCheckboxInLine", () => {
		it("toggles unordered checklist checkboxes", () => {
			expect(toggleChecklistCheckboxInLine("- [ ] Buy milk")).toBe(
				"- [x] Buy milk",
			);
			expect(toggleChecklistCheckboxInLine("- [x] Buy milk")).toBe(
				"- [ ] Buy milk",
			);
			expect(toggleChecklistCheckboxInLine("- [X] Buy milk")).toBe(
				"- [ ] Buy milk",
			);
			expect(toggleChecklistCheckboxInLine("* [ ] Star item")).toBe(
				"* [x] Star item",
			);
			expect(toggleChecklistCheckboxInLine("+ [x] Plus item")).toBe(
				"+ [ ] Plus item",
			);
			expect(toggleChecklistCheckboxInLine("  - [ ] Indented item")).toBe(
				"  - [x] Indented item",
			);
			expect(toggleChecklistCheckboxInLine("- [ ]")).toBe("- [x]");
		});

		it("toggles ordered and blockquoted checklist checkboxes", () => {
			expect(toggleChecklistCheckboxInLine("1. [ ] First card")).toBe(
				"1. [x] First card",
			);
			expect(toggleChecklistCheckboxInLine("12) [x] Twelfth card")).toBe(
				"12) [ ] Twelfth card",
			);
			expect(toggleChecklistCheckboxInLine("> - [ ] Quoted card")).toBe(
				"> - [x] Quoted card",
			);
			expect(toggleChecklistCheckboxInLine(">> - [x] Nested quote")).toBe(
				">> - [ ] Nested quote",
			);
			expect(
				toggleChecklistCheckboxInLine("  > 1. [ ] Quoted ordered card"),
			).toBe("  > 1. [x] Quoted ordered card");
		});

		it("returns null for non-item lines", () => {
			expect(toggleChecklistCheckboxInLine("Just a paragraph")).toBeNull();
			expect(toggleChecklistCheckboxInLine("- Regular list item")).toBeNull();
			expect(
				toggleChecklistCheckboxInLine("- [a] Invalid checkbox"),
			).toBeNull();
			expect(toggleChecklistCheckboxInLine("Text with [ ] inline")).toBeNull();
		});

		it("handles long repetitive inputs in linear time without backtracking", () => {
			const manyDigits = `${"9".repeat(50_000)}!`;
			const manyQuotes = `${"> ".repeat(20_000)}not a card`;
			const start = performance.now();
			expect(toggleChecklistCheckboxInLine(manyDigits)).toBeNull();
			expect(toggleChecklistCheckboxInLine(manyQuotes)).toBeNull();
			expect(performance.now() - start).toBeLessThan(200);
		});
	});

	describe("toggleChecklistCheckboxAtLine", () => {
		it("toggles the item at the exact 1-based line number", () => {
			const md = ["# Title", "- [ ] Item 1", "- [x] Item 2"].join("\n");
			expect(toggleChecklistCheckboxAtLine(md, 2)).toBe(
				["# Title", "- [x] Item 1", "- [x] Item 2"].join("\n"),
			);
			expect(toggleChecklistCheckboxAtLine(md, 3)).toBe(
				["# Title", "- [ ] Item 1", "- [ ] Item 2"].join("\n"),
			);
		});

		it("falls back to nearby item lines within +/- 3 lines", () => {
			const md = ["Paragraph", "", "- [ ] Nearby card"].join("\n");
			expect(toggleChecklistCheckboxAtLine(md, 1)).toBe(
				["Paragraph", "", "- [x] Nearby card"].join("\n"),
			);
		});

		it("returns null when lineNum is invalid or no item exists nearby", () => {
			expect(toggleChecklistCheckboxAtLine("- [ ] Card", undefined)).toBeNull();
			expect(toggleChecklistCheckboxAtLine("- [ ] Card", 0)).toBeNull();
			expect(toggleChecklistCheckboxAtLine("- [ ] Card", 5)).toBeNull();
			expect(toggleChecklistCheckboxAtLine("No cards here", 1)).toBeNull();
		});
	});
});
