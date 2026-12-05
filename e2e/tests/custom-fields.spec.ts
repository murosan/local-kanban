import { expect, test } from "@playwright/test";
import {
	type ApiBoardConfig,
	cleanupCards,
	createCardViaApi,
	getBoardConfig,
	getCardByTitle,
	manualSaveCard,
	saveBoardConfig,
	waitForCardSaved,
} from "./helpers";

test.describe("カスタムフィールド（プリセット定義・全7タイプ・カード操作）", () => {
	const createdCardIds: string[] = [];
	let initialConfig: ApiBoardConfig | null = null;

	test.beforeEach(async ({ page }) => {
		initialConfig = await getBoardConfig(page);
	});

	test.afterEach(async ({ page }) => {
		await cleanupCards(page, createdCardIds);
		createdCardIds.length = 0;
		if (initialConfig) {
			await saveBoardConfig(page, initialConfig);
			initialConfig = null;
		}
	});

	test("ボード設定でプリセットカスタムフィールドを作成・並び替え・削除でき、カードに追加して利用できる", async ({
		page,
	}) => {
		const uid = Date.now();
		const dropdownPresetName = `優先度E2E-${uid}`;
		const checklistPresetName = `レビュー項目E2E-${uid}`;
		const cardTitle = `プリセット利用カード ${uid}`;

		const createdCard = await createCardViaApi(page, {
			title: cardTitle,
			column_id: "col-todo",
		});
		createdCardIds.push(createdCard.id);

		await page.goto("/");

		// 設定モーダルを開き「カスタムフィールド設定」タブへ
		await page.getByTitle("設定").click();
		await expect(
			page.getByRole("heading", {
				name: /ボード＆プリセットフィールド設定/,
				level: 2,
			}),
		).toBeVisible();

		await page.getByRole("button", { name: /カスタムフィールド設定/ }).click();

		// 1. プルダウンのプリセットを追加
		const fieldNameInput = page.getByPlaceholder(
			"フィールド名（例: 優先度, 担当者, 期日, サブカード）",
		);
		const fieldTypeSelect = page
			.locator("select")
			.filter({ has: page.locator('option[value="dropdown"]') })
			.first();

		await fieldNameInput.fill(dropdownPresetName);
		await fieldTypeSelect.selectOption("dropdown");
		await page.getByPlaceholder("選択肢（例: 高, 中, 低）").fill("高, 中, 低");
		await page.getByRole("button", { name: "追加", exact: true }).click();
		await expect(
			page.locator(`input[value="${dropdownPresetName}"]`),
		).toBeVisible();

		// 2. チェックリストのプリセットを追加
		await fieldNameInput.fill(checklistPresetName);
		await fieldTypeSelect.selectOption("checklist");
		await page
			.getByPlaceholder(
				"デフォルト項目（カンマ区切り、例: 要件定義, 実装, テスト）",
			)
			.fill("要件確認, コードレビュー");
		await page.getByRole("button", { name: "追加", exact: true }).click();
		await expect(
			page.locator(`input[value="${checklistPresetName}"]`),
		).toBeVisible();

		// 3. プリセットの順序変更（レビュー項目を上へ移動）
		await page
			.getByRole("button", { name: `"${checklistPresetName}" を上へ移動` })
			.click();

		// 設定を保存
		await page.getByRole("button", { name: "設定を保存" }).click();
		await expect(page.getByText("ボード設定を保存しました")).toBeVisible();

		// リロードしてプリセットが永続化されていることを確認しつつカードに適用
		await page.reload();
		await getCardByTitle(page, cardTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// プリセットからプルダウンを追加
		await page.getByRole("button", { name: "フィールドを追加" }).click();
		await page
			.getByRole("button", { name: new RegExp(dropdownPresetName) })
			.click();

		// プリセットからチェックリストを追加
		await page.getByRole("button", { name: "フィールドを追加" }).click();
		await page
			.getByRole("button", { name: new RegExp(checklistPresetName) })
			.click();

		// プルダウンの値を選択
		const dropdownFieldRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator(`input[value="${dropdownPresetName}"]`) });
		await dropdownFieldRow.locator("select").selectOption("高");

		await manualSaveCard(page);
		await page.keyboard.press("Escape");

		// カード上にプルダウン値とチェックリスト進捗（0/2）が表示される
		const card = getCardByTitle(page, cardTitle);
		await expect(card.getByText(dropdownPresetName)).toBeVisible();
		await expect(card.getByText("高", { exact: true })).toBeVisible();
		await expect(card.getByText(checklistPresetName)).toBeVisible();
		await expect(card.getByText("0/2")).toBeVisible();

		// カード上でチェックリストを展開して直接チェックをトグル -> 1/2 に更新されリロード後も永続化
		await card.getByText(checklistPresetName).click();
		await expect(card.getByText("要件確認")).toBeVisible();
		await card.getByText("要件確認").click();
		await expect(card.getByText("1/2")).toBeVisible();

		await page.reload();
		const reloadedCard = getCardByTitle(page, cardTitle);
		await expect(reloadedCard.getByText("1/2")).toBeVisible();
	});

	test("カード詳細モーダルで全7種類のカスタムフィールドを作成・編集・並び替え・削除でき、カード上に反映される", async ({
		page,
	}) => {
		const uid = Date.now();
		const cardTitle = `全タイプCFカード ${uid}`;

		const createdCard = await createCardViaApi(page, {
			title: cardTitle,
			column_id: "col-todo",
		});
		createdCardIds.push(createdCard.id);

		await page.goto("/");
		await getCardByTitle(page, cardTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		const addAdHocField = async (
			name: string,
			type:
				| "text"
				| "number"
				| "date"
				| "dropdown"
				| "checklist"
				| "checkbox"
				| "link",
			options?: string,
		) => {
			await page.getByRole("button", { name: "フィールドを追加" }).click();
			await page.getByRole("button", { name: "新規フィールド作成" }).click();
			await page
				.getByPlaceholder(
					"フィールド名（例: 優先度, 担当者, 期日, サブカード）",
				)
				.fill(name);
			// ポップオーバー内のセレクト
			const popover = page.locator("div.absolute").filter({
				has: page.getByRole("button", { name: "新規フィールド作成" }),
			});
			await popover.locator("select").selectOption(type);
			if (options) {
				const optInput = popover.locator('input[type="text"]').nth(1);
				await optInput.fill(options);
			}
			await popover.getByRole("button", { name: "追加", exact: true }).click();
		};

		// 1. テキスト
		await addAdHocField("メモ欄", "text");
		await page.getByPlaceholder("メモ欄").fill("テキスト値123");

		// 2. 数値
		await addAdHocField("見積工数", "number");
		const numberRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="見積工数"]') });
		await numberRow.locator('input[type="number"]').fill("8");

		// 3. 日付
		await addAdHocField("期日", "date");
		const dateRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="期日"]') });
		await dateRow.locator('input[type="date"]').fill("2026-12-31");

		// 4. チェックボックス
		await addAdHocField("承認済み", "checkbox");
		const checkboxRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="承認済み"]') });
		await checkboxRow.locator('input[type="checkbox"]').check();

		// 5. プルダウン
		await addAdHocField("種別", "dropdown", "機能, バグ");
		const dropdownRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="種別"]') });
		await dropdownRow.locator("select").selectOption("機能");

		// 6. チェックリスト（項目追加・チェック・順序入替）
		await addAdHocField("手順", "checklist", "ステップA");
		const checklistRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="手順"]') });
		await checklistRow
			.getByPlaceholder("チェック項目の内容を入力...")
			.fill("ステップB");
		await checklistRow
			.getByRole("button", { name: "＋ チェック項目を追加" })
			.click();
		await expect(checklistRow.getByText("0/2 完了 (0%)")).toBeVisible();
		await checklistRow.getByRole("checkbox", { name: "ステップA" }).check();
		await expect(checklistRow.getByText("1/2 完了 (50%)")).toBeVisible();
		await checklistRow
			.getByRole("button", { name: '"ステップB" を上へ移動' })
			.click();

		// 7. リンク（不正URLバリデーション・正常追加・編集）
		await addAdHocField("参考リンク", "link");
		const linkRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="参考リンク"]') });
		const urlInput = linkRow.getByPlaceholder(
			"URL（https://..., vscode://...）",
		);
		const labelInput = linkRow.getByPlaceholder("表示テキスト（任意）");

		// 不正なURLを入力するとバリデーションエラーが表示される
		await urlInput.fill("not-a-valid-url");
		await urlInput.blur();
		await expect(
			linkRow.getByText(/有効なURLを入力してください/),
		).toBeVisible();

		// 正しいURLとラベルを追加
		await labelInput.fill("公式サイト");
		await urlInput.fill("https://example.com/docs");
		await linkRow.getByRole("button", { name: "＋ リンクを追加" }).click();
		await expect(
			linkRow.getByRole("link", { name: "公式サイト" }),
		).toHaveAttribute("href", "https://example.com/docs");

		// フィールドの並び替え（期日を上へ移動）
		await page.getByRole("button", { name: '"期日" を上へ移動' }).click();

		// フィールドの削除（確認ダイアログ承認で「メモ欄」を削除）
		const memoRow = page
			.locator(".sortable-field-item")
			.filter({ has: page.locator('input[value="メモ欄"]') });
		page.once("dialog", (dialog) => dialog.accept());
		await memoRow.getByTitle("削除").click();
		await expect(page.locator('input[value="メモ欄"]')).toBeHidden();

		await waitForCardSaved(page);
		await manualSaveCard(page);
		await page.keyboard.press("Escape");

		// リロードしてカード上の各フィールド表示とリンク展開を確認
		await page.reload();
		const card = getCardByTitle(page, cardTitle);
		await expect(card.getByText("見積工数")).toBeVisible();
		await expect(card.getByText("8", { exact: true })).toBeVisible();
		await expect(card.getByText("2026-12-31")).toBeVisible();
		await expect(card.getByText("承認済み")).toBeVisible();
		await expect(card.getByText("機能")).toBeVisible();
		await expect(card.getByText("1/2")).toBeVisible();
		await expect(card.getByText("メモ欄")).toBeHidden();

		// リンクの <details> を展開してリンク要素を確認
		await card.locator("summary").filter({ hasText: "参考リンク" }).click();
		await expect(
			card.getByRole("link", { name: "公式サイト" }),
		).toHaveAttribute("href", "https://example.com/docs");
	});
});
