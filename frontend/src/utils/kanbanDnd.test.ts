import { describe, expect, it } from "vitest";
import type { Card, Column } from "../types/card";
import {
	findColumnIdForItem,
	getCardPosition,
	hasCardPositionChanged,
	moveCardInList,
	resolveCrossColumnInsertIndex,
} from "./kanbanDnd";

const columns: Column[] = [
	{ id: "todo", name: "Todo" },
	{ id: "doing", name: "Doing" },
	{ id: "done", name: "Done" },
];

const makeCard = (id: string, column_id: string): Card => ({
	id,
	title: id,
	column_id,
	rank: id,
	created_at: "2026-01-01T00:00:00Z",
	updated_at: "2026-01-01T00:00:00Z",
});

describe("kanbanDnd", () => {
	const baseCards: Card[] = [
		makeCard("t1", "todo"),
		makeCard("d1", "doing"),
		makeCard("t2", "todo"),
		makeCard("d2", "doing"),
		makeCard("t3", "todo"),
		makeCard("d3", "doing"),
	];

	describe("findColumnIdForItem", () => {
		it("returns column id when itemId matches a column", () => {
			expect(findColumnIdForItem("done", baseCards, columns)).toBe("done");
		});

		it("returns card column_id when itemId matches a card", () => {
			expect(findColumnIdForItem("d2", baseCards, columns)).toBe("doing");
		});

		it("returns undefined for unknown id", () => {
			expect(
				findColumnIdForItem("unknown", baseCards, columns),
			).toBeUndefined();
		});
	});

	describe("moveCardInList", () => {
		it("moves a card into another column between two cards", () => {
			const moved = moveCardInList(baseCards, "t1", "doing", 1);
			expect(
				moved.filter((t) => t.column_id === "todo").map((t) => t.id),
			).toEqual(["t2", "t3"]);
			expect(
				moved.filter((t) => t.column_id === "doing").map((t) => t.id),
			).toEqual(["d1", "t1", "d2", "d3"]);
			expect(getCardPosition(moved, "t1")).toEqual({
				columnId: "doing",
				index: 1,
				prevId: "d1",
				nextId: "d2",
			});
		});

		it("moves a card to the top of another column", () => {
			const moved = moveCardInList(baseCards, "t2", "doing", 0);
			expect(
				moved.filter((t) => t.column_id === "doing").map((t) => t.id),
			).toEqual(["t2", "d1", "d2", "d3"]);
			expect(getCardPosition(moved, "t2")).toEqual({
				columnId: "doing",
				index: 0,
				prevId: "",
				nextId: "d1",
			});
		});

		it("moves a card to the bottom of another column", () => {
			const moved = moveCardInList(baseCards, "t1", "doing", 3);
			expect(
				moved.filter((t) => t.column_id === "doing").map((t) => t.id),
			).toEqual(["d1", "d2", "d3", "t1"]);
			expect(getCardPosition(moved, "t1")).toEqual({
				columnId: "doing",
				index: 3,
				prevId: "d3",
				nextId: "",
			});
		});

		it("moves a card into an empty column", () => {
			const moved = moveCardInList(baseCards, "t1", "done", 0);
			expect(
				moved.filter((t) => t.column_id === "done").map((t) => t.id),
			).toEqual(["t1"]);
			expect(getCardPosition(moved, "t1")).toEqual({
				columnId: "done",
				index: 0,
				prevId: "",
				nextId: "",
			});
		});

		it("reorders a card within the same column down and up", () => {
			const movedDown = moveCardInList(baseCards, "t1", "todo", 2);
			expect(
				movedDown.filter((t) => t.column_id === "todo").map((t) => t.id),
			).toEqual(["t2", "t3", "t1"]);
			expect(
				movedDown.filter((t) => t.column_id === "doing").map((t) => t.id),
			).toEqual(["d1", "d2", "d3"]);

			const movedUp = moveCardInList(baseCards, "t3", "todo", 0);
			expect(
				movedUp.filter((t) => t.column_id === "todo").map((t) => t.id),
			).toEqual(["t3", "t1", "t2"]);
		});

		it("returns original array reference when moving to the exact same position", () => {
			const result = moveCardInList(baseCards, "t2", "todo", 1);
			expect(result).toBe(baseCards);
		});
	});

	describe("resolveCrossColumnInsertIndex", () => {
		const doingCards = [
			makeCard("d1", "doing"),
			makeCard("d2", "doing"),
			makeCard("d3", "doing"),
		];

		it("inserts before over card when above its midpoint", () => {
			expect(
				resolveCrossColumnInsertIndex({
					overId: "d2",
					overColumnCards: doingCards,
					isOverColumnContainer: false,
					isBelowOverItem: false,
				}),
			).toBe(1);
		});

		it("inserts after over card when below its midpoint", () => {
			expect(
				resolveCrossColumnInsertIndex({
					overId: "d2",
					overColumnCards: doingCards,
					isOverColumnContainer: false,
					isBelowOverItem: true,
				}),
			).toBe(2);
		});

		it("inserts at 0 for empty column container", () => {
			expect(
				resolveCrossColumnInsertIndex({
					overId: "done",
					overColumnCards: [],
					isOverColumnContainer: true,
					isBelowOverItem: false,
				}),
			).toBe(0);
		});

		it("inserts at end for non-empty column container by default, or 0 when above items", () => {
			expect(
				resolveCrossColumnInsertIndex({
					overId: "doing",
					overColumnCards: doingCards,
					isOverColumnContainer: true,
					isBelowOverItem: false,
				}),
			).toBe(3);

			expect(
				resolveCrossColumnInsertIndex({
					overId: "doing",
					overColumnCards: doingCards,
					isOverColumnContainer: true,
					isBelowOverItem: false,
					isAboveColumnItems: true,
				}),
			).toBe(0);
		});
	});

	describe("hasCardPositionChanged", () => {
		it("detects when a card returns to its original position after visiting another column", () => {
			const initialPos = getCardPosition(baseCards, "t2");
			const movedToDoing = moveCardInList(baseCards, "t2", "doing", 1);
			expect(
				hasCardPositionChanged(initialPos, getCardPosition(movedToDoing, "t2")),
			).toBe(true);

			const movedBack = moveCardInList(movedToDoing, "t2", "todo", 1);
			expect(
				hasCardPositionChanged(initialPos, getCardPosition(movedBack, "t2")),
			).toBe(false);
		});

		it("detects when a card returns to the same column at a different position", () => {
			const initialPos = getCardPosition(baseCards, "t2");
			const movedToDoing = moveCardInList(baseCards, "t2", "doing", 1);
			const movedBackDifferentIndex = moveCardInList(
				movedToDoing,
				"t2",
				"todo",
				0,
			);
			expect(
				hasCardPositionChanged(
					initialPos,
					getCardPosition(movedBackDifferentIndex, "t2"),
				),
			).toBe(true);
		});
	});
});
