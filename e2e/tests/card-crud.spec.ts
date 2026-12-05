import { expect, test } from "@playwright/test";
import {
	cleanupCards,
	createCardViaApi,
	getCardByTitle,
	getColumnByName,
	manualSaveCard,
	waitForCardSaved,
} from "./helpers";

test.describe("カード CRUD・自動保存・Undo/Redo・複製・削除", () => {
	const createdCardIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupCards(page, createdCardIds);
		createdCardIds.length = 0;
	});

	test("カードの作成・編集・カラム移動・削除がリロード後も永続化される", async ({
		page,
	}) => {
		const uniqueId = Date.now();
		const initialTitle = `E2E作成カード ${uniqueId}`;
		const updatedTitle = `E2E更新カード ${uniqueId}`;

		await page.goto("/");

		// 1. 新規カード作成 (Todo カラムの追加ボタン)
		await getColumnByName(page, "Todo")
			.getByRole("button", { name: "カードを追加" })
			.click();

		await expect(
			page.getByRole("heading", { name: "新規カード追加", level: 2 }),
		).toBeVisible();

		await page.getByPlaceholder("カードのタイトルを入力...").fill(initialTitle);
		await page.getByRole("button", { name: "追加", exact: true }).click();

		// 作成後に編集モーダルが自動で開く
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();

		await expect(
			getColumnByName(page, "Todo").getByText(initialTitle),
		).toBeVisible();

		// リロードして永続化確認
		await page.reload();
		await expect(
			getColumnByName(page, "Todo").getByText(initialTitle),
		).toBeVisible();

		// 2. カード詳細モーダルを開いてタイトルとカラムを編集
		await getCardByTitle(page, initialTitle).click();

		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		const titleInput = page.getByPlaceholder("例: 認証ロジックを実装する");
		await titleInput.fill(updatedTitle);

		// カラムを In Progress に変更
		const columnSelect = page.locator("form select").first();
		await columnSelect.selectOption("col-in-progress");

		// 手動即時保存をクリックして保存完了を待つ
		await manualSaveCard(page);

		// Escape でモーダルを閉じる
		await page.keyboard.press("Escape");
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();

		await expect(
			getColumnByName(page, "In Progress").getByText(updatedTitle),
		).toBeVisible();
		await expect(page.getByText(initialTitle)).toBeHidden();

		// リロードして編集・移動の永続化確認
		await page.reload();
		await expect(
			getColumnByName(page, "In Progress").getByText(updatedTitle),
		).toBeVisible();

		// 3. 削除確認ダイアログをキャンセルした場合は削除されない
		await getCardByTitle(page, updatedTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		page.once("dialog", (dialog) => dialog.dismiss());
		await page.getByRole("button", { name: "操作メニュー" }).click();
		await page.getByRole("button", { name: "削除", exact: true }).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// 4. 削除確認ダイアログを承認して削除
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

	test("自動保存・Undo/Redo・モーダル最大化・IDコピーが動作する", async ({
		page,
	}) => {
		const uid = Date.now();
		const originalTitle = `自動保存テスト ${uid}`;
		const editedTitle = `自動保存編集後 ${uid}`;

		const card = await createCardViaApi(page, {
			title: originalTitle,
			column_id: "col-todo",
		});
		createdCardIds.push(card.id);

		await page.goto("/");
		await getCardByTitle(page, originalTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// モーダル最大化と元のサイズに戻す
		await page.getByTitle("全画面表示").click();
		await expect(page.getByTitle("元のサイズに戻す")).toBeVisible();
		await page.getByTitle("元のサイズに戻す").click();
		await expect(page.getByTitle("全画面表示")).toBeVisible();

		// カードID表示の確認
		await expect(page.getByTitle("IDをコピー")).toContainText(card.id);

		// タイトルを変更して自動保存（手動保存ボタンを押さずに「保存済み」になるのを待つ）
		const titleInput = page.getByPlaceholder("例: 認証ロジックを実装する");
		await titleInput.fill(editedTitle);
		await waitForCardSaved(page);

		// Undo ボタンで元に戻る
		const undoBtn = page.getByTitle("元に戻す (Cmd+Z / Ctrl+Z)");
		const redoBtn = page.getByTitle("やり直す (Cmd+Shift+Z / Ctrl+Y)");
		await expect(undoBtn).toBeEnabled();
		await undoBtn.click();
		await expect(titleInput).toHaveValue(originalTitle);
		await waitForCardSaved(page);

		// Redo ボタンで再適用される
		await expect(redoBtn).toBeEnabled();
		await redoBtn.click();
		await expect(titleInput).toHaveValue(editedTitle);
		await waitForCardSaved(page);

		// モーダルを閉じてリロード後も自動保存された値が残っている
		await page.keyboard.press("Escape");
		await page.reload();
		await expect(getCardByTitle(page, editedTitle)).toBeVisible();
	});

	test("カード上および詳細モーダルからカードを複製でき、別カラムへも複製できる", async ({
		page,
	}) => {
		const uid = Date.now();
		const baseTitle = `複製元カード ${uid}`;
		const cardDupTitle = `カード複製先 ${uid}`;
		const modalDupTitle = `モーダル複製先 ${uid}`;

		const createdCard = await createCardViaApi(page, {
			title: baseTitle,
			column_id: "col-todo",
			tags: [`duptag-${uid}`],
			content: "複製される本文コンテンツ",
		});
		createdCardIds.push(createdCard.id);

		await page.goto("/");

		// 1. カード上の「複製」ボタンから別カラム(Review)に複製
		const card = getCardByTitle(page, baseTitle);
		await card.hover();
		await card.getByRole("button", { name: "カードを複製" }).click();

		const dialog = page.locator("dialog[open]");
		await expect(
			dialog.getByRole("heading", { name: "カードを複製", level: 2 }),
		).toBeVisible();
		const dupTitleInput = dialog.getByLabel("タイトル");
		await expect(dupTitleInput).toHaveValue(`${baseTitle} (コピー)`);
		await dupTitleInput.fill(cardDupTitle);
		await dialog.getByLabel("複製先カラム").selectOption("col-review");
		await dialog.getByRole("button", { name: "複製", exact: true }).click();

		await expect(dialog).toBeHidden();
		await expect(
			getColumnByName(page, "Review").getByText(cardDupTitle),
		).toBeVisible();

		// 2. カード詳細モーダルの操作メニューから複製（複製後は自動で新しいカードの編集モーダルが開く）
		await getCardByTitle(page, baseTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		await page.getByRole("button", { name: "操作メニュー" }).click();
		await page.getByRole("button", { name: "複製", exact: true }).click();

		await expect(
			dialog.getByRole("heading", { name: "カードを複製", level: 2 }),
		).toBeVisible();
		await dialog.getByLabel("タイトル").fill(modalDupTitle);
		await dialog.getByLabel("複製先カラム").selectOption("col-done");
		await dialog.getByRole("button", { name: "複製", exact: true }).click();

		await expect(dialog).toBeHidden();
		// モーダル複製後は新しいカードの編集画面に切り替わり、タグや本文が引き継がれている
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(modalDupTitle);
		await expect(
			page.getByRole("button", { name: `タグ "duptag-${uid}" を削除` }),
		).toBeVisible();

		await page.keyboard.press("Escape");

		// リロードして複製された2つのカードがそれぞれのカラムに永続化されていることを確認
		await page.reload();
		await expect(
			getColumnByName(page, "Review").getByText(cardDupTitle),
		).toBeVisible();
		await expect(
			getColumnByName(page, "Done").getByText(modalDupTitle),
		).toBeVisible();

		// 複製カードをクリーンアップ
		const res = await page.request.get("/api/cards");
		const allCards = (await res.json()) as { id: string; title: string }[];
		for (const t of allCards) {
			if (t.title === cardDupTitle || t.title === modalDupTitle) {
				createdCardIds.push(t.id);
			}
		}
	});
});
