import type { Card, Column } from "../types/card";

export interface CardPosition {
	columnId: string;
	index: number;
	prevId: string;
	nextId: string;
}

export function findColumnIdForItem(
	itemId: string,
	cards: Card[],
	columns: Column[],
): string | undefined {
	if (columns.some((col) => col.id === itemId)) {
		return itemId;
	}
	return cards.find((t) => t.id === itemId)?.column_id;
}

export function getCardPosition(
	cards: Card[],
	cardId: string,
): CardPosition | null {
	const card = cards.find((t) => t.id === cardId);
	if (!card?.column_id) {
		return null;
	}

	const colCards = cards.filter((t) => t.column_id === card.column_id);
	const index = colCards.findIndex((t) => t.id === cardId);
	if (index === -1) {
		return null;
	}

	return {
		columnId: card.column_id,
		index,
		prevId: index > 0 ? colCards[index - 1].id : "",
		nextId: index < colCards.length - 1 ? colCards[index + 1].id : "",
	};
}

export function hasCardPositionChanged(
	initialPos: CardPosition | null,
	finalPos: CardPosition | null,
): boolean {
	if (!finalPos) {
		return false;
	}
	if (!initialPos) {
		return true;
	}
	return (
		initialPos.columnId !== finalPos.columnId ||
		initialPos.prevId !== finalPos.prevId ||
		initialPos.nextId !== finalPos.nextId
	);
}

export function moveCardInList(
	cards: Card[],
	activeId: string,
	targetColumnId: string,
	targetIndexInColumn: number,
): Card[] {
	const activeIndex = cards.findIndex((t) => t.id === activeId);
	if (activeIndex === -1) {
		return cards;
	}

	const currentCard = cards[activeIndex];
	const currentColCards = cards.filter((t) => t.column_id === targetColumnId);

	const withoutActive = cards.filter((t) => t.id !== activeId);
	const targetColCards = withoutActive.filter(
		(t) => t.column_id === targetColumnId,
	);
	const clampedIndex = Math.max(
		0,
		Math.min(targetIndexInColumn, targetColCards.length),
	);

	if (currentCard.column_id === targetColumnId) {
		const currentIndexInCol = currentColCards.findIndex(
			(t) => t.id === activeId,
		);
		if (currentIndexInCol === clampedIndex) {
			return cards;
		}
	}

	const movedCard: Card = {
		...currentCard,
		column_id: targetColumnId,
	};

	if (targetColCards.length === 0) {
		return [...withoutActive, movedCard];
	}

	const result = [...withoutActive];
	if (clampedIndex < targetColCards.length) {
		const nextCard = targetColCards[clampedIndex];
		const insertAt = result.findIndex((t) => t.id === nextCard.id);
		if (insertAt !== -1) {
			result.splice(insertAt, 0, movedCard);
			return result;
		}
	} else {
		const prevCard = targetColCards[targetColCards.length - 1];
		const prevAt = result.findIndex((t) => t.id === prevCard.id);
		if (prevAt !== -1) {
			result.splice(prevAt + 1, 0, movedCard);
			return result;
		}
	}

	result.push(movedCard);
	return result;
}

export interface CrossColumnInsertParams {
	overId: string;
	overColumnCards: Card[];
	isOverColumnContainer: boolean;
	isBelowOverItem: boolean;
	isAboveColumnItems?: boolean;
}

export function resolveCrossColumnInsertIndex({
	overId,
	overColumnCards,
	isOverColumnContainer,
	isBelowOverItem,
	isAboveColumnItems = false,
}: CrossColumnInsertParams): number {
	if (isOverColumnContainer) {
		if (overColumnCards.length === 0 || isAboveColumnItems) {
			return 0;
		}
		return overColumnCards.length;
	}

	const overIndex = overColumnCards.findIndex((t) => t.id === overId);
	if (overIndex === -1) {
		return overColumnCards.length;
	}

	return isBelowOverItem ? overIndex + 1 : overIndex;
}
