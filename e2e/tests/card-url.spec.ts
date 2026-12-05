import { expect, test } from "@playwright/test";
import {
	cleanupCards,
	createCardViaApi,
	getCardByTitle,
	waitForCardSaved,
} from "./helpers";

const DEFAULT_TITLE = "LocalKanban - Local-First AI-Native Kanban";

test.describe("カードURL同期・直リンク・ページタイトル", () => {
	const createdCardIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupCards(page, createdCardIds);
		createdCardIds.length = 0;
	});

	test("カード開閉とタイトル編集に合わせてURLとページタイトルが同期される", async ({
		page,
	}) => {
		const uid = Date.now();
		const initialTitle = `URL同期テスト ${uid}`;
		const updatedTitle = `URL同期更新後 ${uid}`;

		const card = await createCardViaApi(page, {
			title: initialTitle,
			column_id: "col-todo",
		});
		createdCardIds.push(card.id);

		await page.goto("/");
		await expect(page).toHaveTitle(DEFAULT_TITLE);

		// カードクリックで /cards/:id に遷移し、ページタイトルが更新される
		await getCardByTitle(page, initialTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`/cards/${card.id}$`));
		await expect(page).toHaveTitle(`${initialTitle} - LocalKanban`);

		// タイトルを編集して自動保存されるとページタイトルも更新される
		const titleInput = page.getByPlaceholder("例: 認証ロジックを実装する");
		await titleInput.fill(updatedTitle);
		await waitForCardSaved(page);
		await expect(page).toHaveTitle(`${updatedTitle} - LocalKanban`);

		// モーダルを閉じると / に戻り、ページタイトルもデフォルトに戻る
		await page.keyboard.press("Escape");
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();
		await expect(page).toHaveURL(/\/$/);
		await expect(page).toHaveTitle(DEFAULT_TITLE);
	});

	test("カードURLへ直接アクセス・リロードすると詳細モーダルが表示される", async ({
		page,
	}) => {
		const uid = Date.now();
		const title = `直リンクカード ${uid}`;
		const content = `直リンク本文 ${uid}`;

		const card = await createCardViaApi(page, {
			title,
			column_id: "col-in-progress",
			content,
		});
		createdCardIds.push(card.id);

		// 直接 /cards/:id を開く
		await page.goto(`/cards/${card.id}`);
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(title);
		await expect(page).toHaveTitle(`${title} - LocalKanban`);

		// リロードしても同じカード詳細が開かれる
		await page.reload();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(title);
		await expect(page).toHaveURL(new RegExp(`/cards/${card.id}$`));
		await expect(page).toHaveTitle(`${title} - LocalKanban`);
	});

	test("ブラウザの戻る・進むでモーダル開閉や親カード・サブカード間を移動できる", async ({
		page,
	}) => {
		const uid = Date.now();
		const parentTitle = `親カード履歴 ${uid}`;
		const childTitle = `子カード履歴 ${uid}`;

		const parent = await createCardViaApi(page, {
			title: parentTitle,
			column_id: "col-todo",
		});
		createdCardIds.push(parent.id);

		const child = await createCardViaApi(page, {
			title: childTitle,
			parent_id: parent.id,
			column_id: "",
		});
		createdCardIds.push(child.id);

		await page.goto("/");
		await getCardByTitle(page, parentTitle)
			.getByRole("heading", { name: parentTitle, level: 3, exact: true })
			.click();
		await expect(page).toHaveURL(new RegExp(`/cards/${parent.id}$`));
		await expect(page).toHaveTitle(`${parentTitle} - LocalKanban`);

		// モーダル内のサブカードをクリックして子カードへ移動（サブカードありの場合は初期展開済み）
		await page.getByText(childTitle).click();
		await expect(page).toHaveURL(new RegExp(`/cards/${child.id}$`));
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(childTitle);
		await expect(page).toHaveTitle(`${childTitle} - LocalKanban`);

		// 戻る: 親カードに戻る
		await page.goBack();
		await expect(page).toHaveURL(new RegExp(`/cards/${parent.id}$`));
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(parentTitle);
		await expect(page).toHaveTitle(`${parentTitle} - LocalKanban`);

		// さらに戻る: ボードに戻りモーダルが閉じる
		await page.goBack();
		await expect(page).toHaveURL(/\/$/);
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();
		await expect(page).toHaveTitle(DEFAULT_TITLE);

		// 進む: 親カードが再び開く
		await page.goForward();
		await expect(page).toHaveURL(new RegExp(`/cards/${parent.id}$`));
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(parentTitle);
	});

	test("存在しないカードIDのURLを開くとトースト表示してボードに戻る", async ({
		page,
	}) => {
		await page.goto("/cards/nonexistent_card_id_99999");

		await expect(
			page.getByText("指定されたカードが見つかりませんでした"),
		).toBeVisible();
		await expect(page).toHaveURL(/\/$/);
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeHidden();
		await expect(page).toHaveTitle(DEFAULT_TITLE);
	});
});
