import { expect, test } from "@playwright/test";

test.describe("タスク CRUD と永続化", () => {
	test("タスクの作成・編集・カラム移動・削除がリロード後も永続化される", async ({
		page,
	}) => {
		const uniqueId = Date.now();
		const initialTitle = `E2E作成タスク ${uniqueId}`;
		const updatedTitle = `E2E更新タスク ${uniqueId}`;

		await page.goto("/");

		// 1. 新規タスク作成 (Todo カラムの追加ボタン)
		await page.getByRole("button", { name: "カードを追加" }).first().click();

		await expect(
			page.getByRole("heading", { name: "新規カード追加", level: 2 }),
		).toBeVisible();

		await page
			.getByPlaceholder("カードのタイトルを入力...")
			.fill(initialTitle);
		await page.getByRole("button", { name: "追加", exact: true }).click();

		await expect(page.getByText(initialTitle)).toBeVisible();

		// リロードして永続化確認
		await page.reload();
		await expect(page.getByText(initialTitle)).toBeVisible();

		// 2. タスク詳細モーダルを開いてタイトルとカラムを編集
		await page.getByText(initialTitle).click();

		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		const titleInput = page.getByPlaceholder("例: 認証ロジックを実装する");
		await titleInput.fill(updatedTitle);

		// カラムを In Progress に変更
		const columnSelect = page.locator("form select").first();
		await columnSelect.selectOption("col-in-progress");

		// 手動即時保存をクリックして保存完了を待つ
		const saveButton = page.getByTitle("クリックで手動即時保存");
		await saveButton.click();
		await expect(saveButton).toContainText("保存済み");

		// Escape でモーダルを閉じる
		await page.keyboard.press("Escape");
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();

		await expect(page.getByText(updatedTitle)).toBeVisible();
		await expect(page.getByText(initialTitle)).toBeHidden();

		// リロードして編集・移動の永続化確認
		await page.reload();
		await expect(page.getByText(updatedTitle)).toBeVisible();

		// 3. タスク削除
		await page.getByText(updatedTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		page.once("dialog", (dialog) => dialog.accept());

		await page.getByRole("button", { name: "操作メニュー" }).click();
		await page.getByRole("button", { name: "削除", exact: true }).click();

		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();
		await expect(page.getByText(updatedTitle)).toBeHidden();

		// リロードして削除の永続化確認
		await page.reload();
		await expect(page.getByText(updatedTitle)).toBeHidden();
	});
});
