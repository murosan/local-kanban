export const DEFAULT_DOCUMENT_TITLE =
	"LocalKanban - Local-First AI-Native Kanban";

export const CARD_ROUTE_PREFIX = "/cards/";

/**
 * Extracts a decoded card ID from a pathname matching `/cards/:id` (with optional trailing slash).
 * Returns null if the pathname does not match, has nested segments, or has invalid encoding.
 */
export const parseCardIdFromPathname = (pathname: string): string | null => {
	if (!pathname.startsWith(CARD_ROUTE_PREFIX)) {
		return null;
	}
	const remainder = pathname.slice(CARD_ROUTE_PREFIX.length);
	const normalized = remainder.endsWith("/")
		? remainder.slice(0, -1)
		: remainder;
	if (!normalized || normalized.includes("/")) {
		return null;
	}
	try {
		const decoded = decodeURIComponent(normalized).trim();
		return decoded.length > 0 ? decoded : null;
	} catch {
		return null;
	}
};

export const buildCardPath = (cardId: string): string =>
	`${CARD_ROUTE_PREFIX}${encodeURIComponent(cardId)}`;

export const formatDocumentTitle = (cardTitle?: string | null): string => {
	const trimmed = cardTitle?.trim();
	return trimmed ? `${trimmed} - LocalKanban` : DEFAULT_DOCUMENT_TITLE;
};

export const navigateToCard = (
	cardId: string,
	options?: { replace?: boolean },
): void => {
	const targetPath = buildCardPath(cardId);
	if (
		window.location.pathname === targetPath &&
		window.location.search === "" &&
		window.location.hash === ""
	) {
		return;
	}
	if (options?.replace) {
		window.history.replaceState(null, "", targetPath);
	} else {
		window.history.pushState(null, "", targetPath);
	}
};

export const navigateToBoard = (options?: { replace?: boolean }): void => {
	if (
		window.location.pathname === "/" &&
		window.location.search === "" &&
		window.location.hash === ""
	) {
		return;
	}
	if (options?.replace) {
		window.history.replaceState(null, "", "/");
	} else {
		window.history.pushState(null, "", "/");
	}
};
