import { expect, test } from "@playwright/test";

test.describe("カンバンボード基本表示とUI操作", () => {
	test("初期ボード・デフォルトカラム・サンプルタスクが表示される", async ({
		page,
	}) => {
		await page.goto("/");

		await expect(
			page.getByRole("heading", { name: "LocalKanban", level: 1 }),
		).toBeVisible();

		for (const columnName of ["Todo", "In Progress", "Review", "Done"]) {
			await expect(
				page.getByRole("heading", { name: columnName, level: 2 }),
			).toBeVisible();
		}

		await expect(
			page.getByText("LocalKanban Phase 1プロトタイプ動作確認"),
		).toBeVisible();
		await expect(
			page.getByText("dnd-kit によるカンバンカード並び替え実装"),
		).toBeVisible();
		await expect(page.getByText("Docker Compose 構成の定義")).toBeVisible();
	});

	test("検索バーでタスクを絞り込みできる", async ({ page }) => {
		await page.goto("/");

		const searchInput = page.getByPlaceholder(
			"カード、タグ、本文、カスタムフィールドを検索...",
		);
		await expect(searchInput).toBeVisible();

		await searchInput.fill("Docker Compose");

		await expect(page.getByText("Docker Compose 構成の定義")).toBeVisible();
		await expect(
			page.getByText("LocalKanban Phase 1プロトタイプ動作確認"),
		).toBeHidden();

		await searchInput.clear();

		await expect(
			page.getByText("LocalKanban Phase 1プロトタイプ動作確認"),
		).toBeVisible();
	});

	test("言語切替ボタンで日本語と英語を切り替えられる", async ({ page }) => {
		await page.goto("/");

		const langButton = page.getByTitle("言語を切り替え (日本語 / English)");
		await expect(langButton).toHaveText("JA");

		await langButton.click();
		await expect(
			page.getByTitle("Switch Language (日本語 / English)"),
		).toHaveText("EN");
		await expect(page.getByText("Local-First Kanban")).toBeVisible();

		await page.getByTitle("Switch Language (日本語 / English)").click();
		await expect(
			page.getByTitle("言語を切り替え (日本語 / English)"),
		).toHaveText("JA");
		await expect(page.getByText("ローカルファースト カンバン")).toBeVisible();
	});
});
