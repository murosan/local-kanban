import type {
	BoardConfig,
	Card,
	CustomFieldValue,
	SubcardRef,
} from "../types/card";

const API_BASE = import.meta.env.VITE_API_BASE_URL || "/api";

async function parseApiError(res: Response, fallback: string): Promise<Error> {
	try {
		const data = (await res.json()) as { error?: string };
		if (data?.error) {
			return new Error(data.error);
		}
	} catch {
		// ignore non-JSON error body
	}
	return new Error(fallback);
}

export async function fetchBoardConfig(): Promise<BoardConfig> {
	const res = await fetch(`${API_BASE}/config`);
	if (!res.ok) throw await parseApiError(res, "Failed to fetch board config");
	return res.json();
}

export async function saveBoardConfig(
	config: BoardConfig,
): Promise<BoardConfig> {
	const res = await fetch(`${API_BASE}/config`, {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify(config),
	});
	if (!res.ok) throw await parseApiError(res, "Failed to save board config");
	return res.json();
}

export interface FetchCardsOptions {
	includeHidden?: boolean;
	includeArchived?: boolean;
}

export async function fetchCards(
	query?: string,
	options?: FetchCardsOptions,
): Promise<Card[]> {
	const params = new URLSearchParams();
	if (query) {
		params.set("q", query);
	}
	if (options?.includeHidden) {
		params.set("include_hidden", "true");
	}
	if (options?.includeArchived) {
		params.set("include_archived", "true");
	}
	const qs = params.toString();
	const url = qs ? `${API_BASE}/cards?${qs}` : `${API_BASE}/cards`;
	const res = await fetch(url);
	if (!res.ok) throw await parseApiError(res, "Failed to fetch cards");
	const data = await res.json();
	return data || [];
}

export async function fetchCardById(id: string): Promise<Card> {
	const res = await fetch(`${API_BASE}/cards/${encodeURIComponent(id)}`);
	if (!res.ok) throw await parseApiError(res, "Failed to fetch card detail");
	return res.json();
}

export async function fetchTags(): Promise<string[]> {
	const res = await fetch(`${API_BASE}/tags`);
	if (!res.ok) throw await parseApiError(res, "Failed to fetch tags");
	const data = await res.json();
	return data || [];
}

export interface CreateCardPayload {
	parent_id?: string;
	title: string;
	column_id?: string;
	tags?: string[];
	custom_fields?: CustomFieldValue[];
	subcards?: SubcardRef[];
	content?: string;
	prev_id?: string;
	next_id?: string;
}

export async function createCard(payload: CreateCardPayload): Promise<Card> {
	const res = await fetch(`${API_BASE}/cards`, {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify(payload),
	});
	if (!res.ok) throw await parseApiError(res, "Failed to create card");
	return res.json();
}

export interface UpdateCardPayload {
	parent_id?: string;
	title?: string;
	column_id?: string;
	tags?: string[];
	custom_fields?: CustomFieldValue[];
	subcards?: SubcardRef[];
	content?: string;
	rank?: string;
	prev_id?: string;
	next_id?: string;
}

export async function updateCard(
	id: string,
	payload: UpdateCardPayload,
): Promise<Card> {
	const res = await fetch(`${API_BASE}/cards/${encodeURIComponent(id)}`, {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify(payload),
	});
	if (!res.ok) throw await parseApiError(res, "Failed to update card");
	return res.json();
}

export async function deleteCard(id: string): Promise<void> {
	const res = await fetch(`${API_BASE}/cards/${encodeURIComponent(id)}`, {
		method: "DELETE",
	});
	if (!res.ok) throw await parseApiError(res, "Failed to delete card");
}

export interface DuplicateCardPayload {
	title?: string;
	column_id?: string;
	include_subcards?: boolean;
}

export async function duplicateCard(
	id: string,
	payload?: DuplicateCardPayload,
): Promise<Card> {
	const res = await fetch(
		`${API_BASE}/cards/${encodeURIComponent(id)}/duplicate`,
		{
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: payload ? JSON.stringify(payload) : undefined,
		},
	);
	if (!res.ok) throw await parseApiError(res, "Failed to duplicate card");
	return res.json();
}

export async function rebuildCache(): Promise<{
	message: string;
	count: number;
}> {
	const res = await fetch(`${API_BASE}/rebuild`, {
		method: "POST",
	});
	if (!res.ok)
		throw await parseApiError(res, "Failed to rebuild database cache");
	return res.json();
}
