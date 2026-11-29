import { expect, test } from "@playwright/test";
import {
	cleanupTasks,
	createTaskViaApi,
	getCardByTitle,
	getColumnByName,
} from "./helpers";

test.describe("サブタスク・親子階層機能", () => {
	const createdTaskIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupTasks(page, createdTaskIds);
		createdTaskIds.length = 0;
	});

	test("モーダルとカード上からサブタスク追加・完了トグル・親子間ナビゲーションができる", async ({
		page,
	}) => {
		const uid = Date.now();
		const parentTitle = `親タスク ${uid}`;
		const sub1Title = `子タスク1 ${uid}`;
		const sub2Title = `子タスク2 ${uid}`;

		const parent = await createTaskViaApi(page, {
			title: parentTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(parent.id);

		await page.goto("/");
		await getCardByTitle(page, parentTitle).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();

		// アコーディオン「サブタスク・親タスク」を展開
		await page.getByText("サブタスク・親タスク").click();

		// 1. モーダルからサブタスク1を追加
		await page.getByRole("button", { name: "サブタスクを追加" }).click();
		await page.getByPlaceholder("サブタスクを入力してEnter...").fill(sub1Title);
		await page.getByRole("button", { name: "追加", exact: true }).click();

		await expect(page.getByText(sub1Title)).toBeVisible();
		await expect(page.getByText("0/1 完了 (0%)")).toBeVisible();

		// 2. サブタスクタイトルをクリックしてサブタスク自身の編集モーダルへ遷移
		await page.getByText(sub1Title).click();
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(sub1Title);
		// 親タスク名が表示されており、クリックで親へ戻れる
		const parentLinkBtn = page
			.getByRole("button", { name: parentTitle, exact: true })
			.first();
		await expect(parentLinkBtn).toBeVisible();
		await parentLinkBtn.click();
		await expect(
			page.getByPlaceholder("例: 認証ロジックを実装する"),
		).toHaveValue(parentTitle);

		// モーダルを閉じる
		await page.keyboard.press("Escape");

		// 3. ボード上の親カードでサブタスクを展開し、カード上から直接トグル＆クイック追加
		const parentCard = getCardByTitle(page, parentTitle);
		await expect(parentCard.getByText("0/1")).toBeVisible();
		await parentCard.getByText("サブタスク", { exact: true }).click();
		await expect(parentCard.getByText(sub1Title)).toBeVisible();

		// カード上のチェックボックスボタンで sub1 を完了にする
		await parentCard
			.locator("div.group\\/item")
			.filter({ hasText: sub1Title })
			.locator("button")
			.click();
		await expect(parentCard.getByText("1/1")).toBeVisible();

		// カード上のクイック追加欄から sub2 を追加
		const quickAddInput = parentCard.getByPlaceholder("＋ サブタスクを追加...");
		await quickAddInput.fill(sub2Title);
		await quickAddInput.press("Enter");
		await expect(parentCard.getByText(sub2Title)).toBeVisible();
		await expect(parentCard.getByText("1/2")).toBeVisible();

		// リロード後も進捗 1/2 が永続化されている
		await page.reload();
		await expect(
			getCardByTitle(page, parentTitle).getByText("1/2"),
		).toBeVisible();
	});

	test("既存カードのサブタスク紐付け・紐付け解除（ボード復帰）・完全削除ができる", async ({
		page,
	}) => {
		const uid = Date.now();
		const parentTitle = `階層親カード ${uid}`;
		const standaloneTitle = `紐付け対象カード ${uid}`;
		const deleteSubTitle = `完全削除サブタスク ${uid}`;

		const parent = await createTaskViaApi(page, {
			title: parentTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(parent.id);

		const standalone = await createTaskViaApi(page, {
			title: standaloneTitle,
			column_id: "col-in-progress",
		});
		createdTaskIds.push(standalone.id);

		await page.goto("/");
		await expect(getCardByTitle(page, standaloneTitle)).toBeVisible();

		// 1. 親カードを開いて既存カードをIDでサブタスクとして紐付け
		await getCardByTitle(page, parentTitle).click();
		await page.getByText("サブタスク・親タスク").click();
		await page.getByRole("button", { name: "既存カードを紐付け" }).click();
		await page
			.getByPlaceholder("紐付けるカードのIDを入力...")
			.fill(standalone.id);
		await page.getByRole("button", { name: "紐付け", exact: true }).click();

		await expect(page.getByText(standaloneTitle)).toBeVisible();

		// ついでに完全削除用の新規サブタスクも追加
		await page.getByRole("button", { name: "サブタスクを追加" }).click();
		await page
			.getByPlaceholder("サブタスクを入力してEnter...")
			.fill(deleteSubTitle);
		await page.getByRole("button", { name: "追加", exact: true }).click();
		await expect(page.getByText(deleteSubTitle)).toBeVisible();

		// 2. deleteSubTitle を「カードを完全に削除」で削除
		const deleteSubRow = page
			.locator("div.group\\/subtask")
			.filter({ hasText: deleteSubTitle });
		await deleteSubRow.hover();
		await deleteSubRow.getByTitle("サブタスクの削除・解除").click();
		await expect(
			page.getByRole("heading", { name: "サブタスクの操作", level: 3 }),
		).toBeVisible();
		await page.getByRole("button", { name: /カードを完全に削除/ }).click();
		await expect(page.getByText(deleteSubTitle)).toBeHidden();

		// 3. standaloneTitle の紐付けを解除して単独カードとしてボードに戻す
		const standaloneSubRow = page
			.locator("div.group\\/subtask")
			.filter({ hasText: standaloneTitle });
		await standaloneSubRow.hover();
		await standaloneSubRow.getByTitle("サブタスクの削除・解除").click();
		await expect(
			page.getByRole("heading", { name: "サブタスクの操作", level: 3 }),
		).toBeVisible();

		// column_id があるためボタン直接クリックで解除される
		await page
			.getByRole("button", { name: /親タスクとの紐付けを解除/ })
			.click();
		await expect(standaloneSubRow).toBeHidden();

		// モーダルを閉じて、standaloneTitle が In Progress カラムに単独カードとして戻っていることを確認
		await page.keyboard.press("Escape");
		await expect(
			getColumnByName(page, "In Progress").getByText(standaloneTitle),
		).toBeVisible();
		await expect(page.getByText(deleteSubTitle)).toBeHidden();
	});

	test("子カード側から親タスクを設定し、親タスクを解除してボードに戻せる", async ({
		page,
	}) => {
		const uid = Date.now();
		const parentTitle = `指定先親カード ${uid}`;
		const childTitle = `子になるカード ${uid}`;

		const parent = await createTaskViaApi(page, {
			title: parentTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(parent.id);

		const child = await createTaskViaApi(page, {
			title: childTitle,
			column_id: "col-review",
		});
		createdTaskIds.push(child.id);

		await page.goto("/");
		await getCardByTitle(page, childTitle).click();
		await page.getByText("サブタスク・親タスク").click();

		// 親タスクを設定
		await page.getByRole("button", { name: "親タスクを設定" }).click();
		await page.getByPlaceholder("親タスクのIDを入力...").fill(parent.id);
		await page.getByRole("button", { name: "紐付け", exact: true }).click();
		await expect(
			page.getByRole("button", { name: parentTitle, exact: true }),
		).toBeVisible();

		// 親タスクを解除
		await page.getByTitle("親タスクを解除").click();
		await expect(
			page.getByRole("heading", { name: "親タスクを解除", level: 3 }),
		).toBeVisible();
		await page
			.getByRole("button", { name: "親タスクを解除", exact: true })
			.last()
			.click();

		await expect(
			page.getByRole("button", { name: "親タスクを設定" }),
		).toBeVisible();

		await page.keyboard.press("Escape");
		await expect(
			getColumnByName(page, "Review").getByText(childTitle),
		).toBeVisible();
	});
});
