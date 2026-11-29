import { expect, test } from "@playwright/test";
import {
	cleanupTasks,
	createTaskViaApi,
	getCardByTitle,
	manualSaveTask,
	waitForTaskSaved,
} from "./helpers";

test.describe("タグ入力とMarkdownエディタ機能", () => {
	const createdTaskIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupTasks(page, createdTaskIds);
		createdTaskIds.length = 0;
	});

	test("タグの追加（Enter・カンマ・サジェスト選択）・削除（×ボタン・Backspace）とカード表示が動作する", async ({
		page,
	}) => {
		const uid = Date.now();
		const existingTag = `suggest-${uid}`;
		const tag1 = `alpha-${uid}`;
		const tag2 = `beta-${uid}`;

		// サジェスト候補に出現させる既存タグを持つタスクを作成
		const seedTask = await createTaskViaApi(page, {
			title: `タグ候補元 ${uid}`,
			column_id: "col-todo",
			tags: [existingTag],
		});
		createdTaskIds.push(seedTask.id);

		const targetTitle = `タグ操作テスト ${uid}`;
		const targetTask = await createTaskViaApi(page, {
			title: targetTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(targetTask.id);

		await page.goto("/");
		await getCardByTitle(page, targetTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		const tagInput = page.locator('input[role="combobox"]');

		// 1. Enter で追加
		await tagInput.fill(tag1);
		await tagInput.press("Enter");
		await expect(
			page.getByRole("button", { name: `タグ "${tag1}" を削除` }),
		).toBeVisible();

		// 2. カンマ入力で追加
		await tagInput.fill(`${tag2},`);
		await expect(
			page.getByRole("button", { name: `タグ "${tag2}" を削除` }),
		).toBeVisible();

		// 3. サジェスト候補から既存タグを選択して追加
		await tagInput.fill(`suggest-${uid}`);
		await page.getByRole("option", { name: new RegExp(existingTag) }).click();
		await expect(
			page.getByRole("button", { name: `タグ "${existingTag}" を削除` }),
		).toBeVisible();

		// 4. Backspace で末尾タグ(existingTag)を削除
		await tagInput.click();
		await tagInput.press("Backspace");
		await expect(
			page.getByRole("button", { name: `タグ "${existingTag}" を削除` }),
		).toBeHidden();

		// 5. ×ボタンで tag2 を削除
		await page.getByRole("button", { name: `タグ "${tag2}" を削除` }).click();
		await expect(
			page.getByRole("button", { name: `タグ "${tag2}" を削除` }),
		).toBeHidden();

		await manualSaveTask(page);
		await page.keyboard.press("Escape");

		// リロード後、残った tag1 のみカードに表示されている
		await page.reload();
		const card = getCardByTitle(page, targetTitle);
		await expect(card.getByText(tag1)).toBeVisible();
		await expect(card.getByText(tag2)).toBeHidden();
	});

	test("Markdownエディタのモード切替・書式ツールバー・プレビューチェックボックス・目次・フォーカスモードが動作する", async ({
		page,
	}) => {
		const uid = Date.now();
		const taskTitle = `Markdownテスト ${uid}`;

		const task = await createTaskViaApi(page, {
			title: taskTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(task.id);

		await page.goto("/");
		await getCardByTitle(page, taskTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// 編集モードを確実にする
		await page.getByRole("button", { name: "編集", exact: true }).click();

		const textarea = page.getByPlaceholder(
			"カードの詳細説明やチェックリストを記入...",
		);
		await expect(textarea).toBeVisible();

		// ツールバーボタンで太字を挿入
		await textarea.click();
		await page.getByTitle("太字").click();
		await expect(textarea).toHaveValue("**太字**");

		// 見出し・チェックリスト・コードブロックを含むMarkdownを入力
		const mdContent = [
			"# 概要セクション",
			"",
			"- [ ] 未完了タスク項目",
			"- [x] 完了済みタスク項目",
			"",
			"## 実装メモ",
			"",
			"```javascript",
			"const x = 42;",
			"```",
		].join("\n");
		await textarea.fill(mdContent);
		await waitForTaskSaved(page);

		// 分割表示モードに切り替え
		await page.getByRole("button", { name: "分割表示", exact: true }).click();
		await expect(textarea).toBeVisible();
		await expect(
			page.getByRole("heading", { name: "概要セクション", level: 1 }),
		).toBeVisible();
		await expect(
			page.getByRole("heading", { name: "実装メモ", level: 2 }),
		).toBeVisible();

		// プレビュー側のGFMチェックボックスをクリックしてMarkdownが更新されることを確認
		const previewCheckboxes = page.locator(
			'input[type="checkbox"]:not([aria-label])',
		);
		await expect(previewCheckboxes.first()).not.toBeChecked();
		await previewCheckboxes.first().click();
		await expect(textarea).toHaveValue(/- \[x\] 未完了タスク項目/);
		await waitForTaskSaved(page);

		// リッチ表示（プレビュー専用）モードに切り替え
		await page.getByRole("button", { name: "リッチ表示", exact: true }).click();
		await expect(textarea).toBeHidden();
		await expect(
			page.getByRole("heading", { name: "概要セクション", level: 1 }),
		).toBeVisible();

		// 目次（TOC）パネルを開いて見出しが表示されることを確認
		await page.getByTitle("目次の表示切り替え").click();
		await expect(
			page.locator("[data-toc-id]").filter({ hasText: "概要セクション" }),
		).toBeVisible();
		await expect(
			page.locator("[data-toc-id]").filter({ hasText: "実装メモ" }),
		).toBeVisible();
		// 目次項目をクリックしてジャンプできる
		await page
			.locator("[data-toc-id]")
			.filter({ hasText: "実装メモ" })
			.click();
		// 目次を閉じる
		await page.getByTitle("目次の表示切り替え").click();

		// フォーカスモード（全画面拡大）に入り、Escape でフォーカスモードのみ解除（モーダルは閉じない）
		await page.getByTitle("編集画面いっぱいに拡大 (フォーカス表示)").click();
		await expect(page.getByTitle("フォーカス表示解除")).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(page.getByTitle("フォーカス表示解除")).toBeHidden();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// 編集モードに戻してから保存・閉じる
		await page.getByRole("button", { name: "編集", exact: true }).click();
		await manualSaveTask(page);
		await page.keyboard.press("Escape");

		// リロード後もMarkdown内容が永続化されている
		await page.reload();
		await getCardByTitle(page, taskTitle).click();
		await expect(
			page.getByPlaceholder("カードの詳細説明やチェックリストを記入..."),
		).toHaveValue(/- \[x\] 未完了タスク項目/);
	});
});
