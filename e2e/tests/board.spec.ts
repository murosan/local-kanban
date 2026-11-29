import { expect, test } from "@playwright/test";
import {
	cleanupTasks,
	createTaskViaApi,
	getCardByTitle,
	getColumnByName,
} from "./helpers";

test.describe("カンバンボード基本表示・検索・ヘッダー操作", () => {
	const createdTaskIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupTasks(page, createdTaskIds);
		createdTaskIds.length = 0;
	});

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

	test("検索バーでタイトル・タグ・本文・カスタムフィールド・サブタスクを絞り込みできる", async ({
		page,
	}) => {
		const uid = Date.now();
		const targetTitle = `検索対象カード ${uid}`;
		const otherTitle = `検索非対象カード ${uid}`;
		const uniqueTag = `tagsearch${uid}`;
		const uniqueBody = `bodykeyword${uid}`;
		const uniqueCfVal = `cfkeyword${uid}`;
		const uniqueSubTitle = `subkeyword${uid}`;

		const target = await createTaskViaApi(page, {
			title: targetTitle,
			column_id: "col-todo",
			tags: [uniqueTag],
			content: `詳細本文に ${uniqueBody} を含む`,
			custom_fields: [
				{
					id: `cf-${uid}`,
					name: "担当者",
					type: "text",
					value: uniqueCfVal,
					enabled: true,
				},
			],
		});
		createdTaskIds.push(target.id);

		const sub = await createTaskViaApi(page, {
			title: uniqueSubTitle,
			parent_id: target.id,
			column_id: "",
		});
		createdTaskIds.push(sub.id);

		const other = await createTaskViaApi(page, {
			title: otherTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(other.id);

		await page.goto("/");
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeVisible();

		const searchInput = page.getByPlaceholder(
			"カード、タグ、本文、カスタムフィールドを検索...",
		);

		// 1. タイトル検索
		await searchInput.fill(targetTitle);
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeHidden();

		// 2. タグ検索
		await searchInput.fill(uniqueTag);
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeHidden();

		// 3. 本文検索
		await searchInput.fill(uniqueBody);
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeHidden();

		// 4. カスタムフィールド値検索
		await searchInput.fill(uniqueCfVal);
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeHidden();

		// 5. サブタスクタイトルで親カードがヒットする
		await searchInput.fill(uniqueSubTitle);
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeHidden();

		// 6. クリアで全件戻る
		await searchInput.clear();
		await expect(getCardByTitle(page, targetTitle)).toBeVisible();
		await expect(getCardByTitle(page, otherTitle)).toBeVisible();
	});

	test("言語切替ボタンで日本語と英語を切り替えられ、リロード後も維持される", async ({
		page,
	}) => {
		await page.goto("/");

		const langButton = page.getByTitle("言語を切り替え (日本語 / English)");
		await expect(langButton).toHaveText("JA");

		await langButton.click();
		await expect(
			page.getByTitle("Switch Language (日本語 / English)"),
		).toHaveText("EN");
		await expect(page.getByText("Local-First Kanban")).toBeVisible();

		// リロード後も英語が維持される
		await page.reload();
		await expect(
			page.getByTitle("Switch Language (日本語 / English)"),
		).toHaveText("EN");
		await expect(page.getByText("Local-First Kanban")).toBeVisible();

		// 日本語に戻す
		await page.getByTitle("Switch Language (日本語 / English)").click();
		await expect(
			page.getByTitle("言語を切り替え (日本語 / English)"),
		).toHaveText("JA");
		await expect(page.getByText("ローカルファースト カンバン")).toBeVisible();
	});

	test("同期ボタンとDB再構築ボタンで最新データの取得とキャッシュ再構築ができる", async ({
		page,
	}) => {
		const uid = Date.now();
		const externalTitle = `外部API作成タスク ${uid}`;

		await page.goto("/");
		await expect(getCardByTitle(page, externalTitle)).toBeHidden();

		// ページを開いた状態でバックエンドAPI経由でタスク作成
		const created = await createTaskViaApi(page, {
			title: externalTitle,
			column_id: "col-review",
		});
		createdTaskIds.push(created.id);

		// 同期ボタンをクリックしてボードに反映されることを確認
		await page.getByTitle("同期").click();
		await expect(
			getColumnByName(page, "Review").getByText(externalTitle),
		).toBeVisible();

		// DB再構築ボタンをクリックして成功トーストが表示されることを確認
		await page.getByTitle("DB再構築").click();
		await expect(page.getByText(/データベースを再構築しました/)).toBeVisible();
	});
});
