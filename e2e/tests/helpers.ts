import { expect, type Page } from "@playwright/test";

export interface ApiColumn {
	id: string;
	name: string;
	color?: string;
	order?: number;
	visible?: boolean;
	archived?: boolean;
	archived_at?: string;
	show_cards?: boolean;
	show_card_details?: boolean;
}

export interface ApiBoardConfig {
	columns: ApiColumn[];
	lanes?: { id: string; column_ids: string[] }[];
	custom_fields?: unknown[];
	theme?: {
		name: string;
		primaryBg?: string;
		cardBg?: string;
		accentColor?: string;
		textColor?: string;
	};
	language?: string;
}

export interface ApiTask {
	id: string;
	title: string;
	column_id: string;
	parent_id?: string;
	tags?: string[];
	content?: string;
	custom_fields?: unknown[];
	subtasks?: { id: string; completed: boolean }[];
}

export async function getBoardConfig(page: Page): Promise<ApiBoardConfig> {
	const res = await page.request.get("/api/config");
	expect(res.ok()).toBeTruthy();
	return (await res.json()) as ApiBoardConfig;
}

export async function saveBoardConfig(
	page: Page,
	config: ApiBoardConfig,
): Promise<ApiBoardConfig> {
	const res = await page.request.put("/api/config", { data: config });
	expect(res.ok()).toBeTruthy();
	return (await res.json()) as ApiBoardConfig;
}

export async function createTaskViaApi(
	page: Page,
	payload: Partial<ApiTask> & { title: string },
): Promise<ApiTask> {
	const res = await page.request.post("/api/tasks", {
		data: {
			column_id: "col-todo",
			...payload,
		},
	});
	expect(res.ok()).toBeTruthy();
	return (await res.json()) as ApiTask;
}

export async function deleteTaskViaApi(
	page: Page,
	taskId: string,
): Promise<void> {
	await page.request.delete(`/api/tasks/${encodeURIComponent(taskId)}`);
}

export async function cleanupTasks(
	page: Page,
	taskIds: string[],
): Promise<void> {
	for (const id of taskIds) {
		await deleteTaskViaApi(page, id);
	}
}

export async function waitForTaskSaved(page: Page): Promise<void> {
	const saveButton = page.getByTitle("クリックで手動即時保存");
	await expect(saveButton).toContainText("保存済み");
}

export async function manualSaveTask(page: Page): Promise<void> {
	const saveButton = page.getByTitle("クリックで手動即時保存");
	await saveButton.click();
	await expect(saveButton).toContainText("保存済み");
}

/**
 * Returns the container locator for a column by its heading name.
 */
export function getColumnByName(page: Page, columnName: string) {
	return page
		.locator("div.glass-panel")
		.filter({
			has: page.getByRole("heading", {
				name: columnName,
				level: 2,
				exact: true,
			}),
		})
		.first();
}

/**
 * Returns the locator for a task card by its title.
 */
export function getCardByTitle(page: Page, title: string) {
	return page
		.locator("div.glass-card")
		.filter({
			has: page.getByRole("heading", { name: title, level: 3, exact: true }),
		})
		.first();
}
