import { describe, expect, it } from "vitest";
import type { Column } from "../types/task";
import {
	resolveDuplicateSelectableColumns,
	resolveInitialDuplicateColumnId,
} from "./DuplicateTaskModal";

const columns: Column[] = [
	{ id: "col-done", name: "Done", order: 2, visible: true },
	{ id: "col-todo", name: "Todo", order: 0, visible: true },
	{ id: "col-hidden", name: "Backlog", order: 3, visible: false },
	{ id: "col-doing", name: "Doing", order: 1, visible: true },
	{ id: "col-archived", name: "Archived", order: 4, archived: true },
];

describe("DuplicateTaskModal column resolution", () => {
	it("returns active columns sorted by order and excludes archived columns by default", () => {
		const selectable = resolveDuplicateSelectableColumns(columns, "col-todo");
		expect(selectable.map((c) => c.id)).toEqual([
			"col-todo",
			"col-doing",
			"col-done",
			"col-hidden",
		]);
	});

	it("includes the task's current column when that column is archived", () => {
		const selectable = resolveDuplicateSelectableColumns(
			columns,
			"col-archived",
		);
		expect(selectable.map((c) => c.id)).toEqual([
			"col-todo",
			"col-doing",
			"col-done",
			"col-hidden",
			"col-archived",
		]);
	});

	it("defaults root card to its current column when present", () => {
		expect(
			resolveInitialDuplicateColumnId({ column_id: "col-doing" }, columns),
		).toBe("col-doing");
	});

	it("falls back to the default active column when root card column is missing", () => {
		expect(
			resolveInitialDuplicateColumnId({ column_id: "col-deleted" }, columns),
		).toBe("col-todo");
	});

	it("preserves empty column for subtasks without a column", () => {
		expect(
			resolveInitialDuplicateColumnId(
				{ column_id: "", parent_id: "parent-1" },
				columns,
			),
		).toBe("");
	});

	it("preserves assigned column for subtasks with a valid column", () => {
		expect(
			resolveInitialDuplicateColumnId(
				{ column_id: "col-done", parent_id: "parent-1" },
				columns,
			),
		).toBe("col-done");
	});
});
