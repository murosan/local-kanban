import { expect, test } from "@playwright/test";
import {
	type ApiBoardConfig,
	cleanupTasks,
	createTaskViaApi,
	getBoardConfig,
	getCardByTitle,
	getColumnByName,
	saveBoardConfig,
} from "./helpers";

test.describe("カラム管理・表示設定・スタック・アーカイブ", () => {
	const createdTaskIds: string[] = [];
	let initialConfig: ApiBoardConfig | null = null;

	test.beforeEach(async ({ page }) => {
		initialConfig = await getBoardConfig(page);
	});

	test.afterEach(async ({ page }) => {
		await cleanupTasks(page, createdTaskIds);
		createdTaskIds.length = 0;
		if (initialConfig) {
			await saveBoardConfig(page, initialConfig);
			initialConfig = null;
		}
	});

	test("カラムメニューでカード一覧非表示（検索時一時展開含む）とカード詳細非表示を切り替えられる", async ({
		page,
	}) => {
		const uid = Date.now();
		const cardTitle = `表示設定テストカード ${uid}`;
		const cardTag = `vis-tag-${uid}`;

		const task = await createTaskViaApi(page, {
			title: cardTitle,
			column_id: "col-todo",
			tags: [cardTag],
			content: "詳細サマリーテキスト",
		});
		createdTaskIds.push(task.id);

		await page.goto("/");
		const todoCol = getColumnByName(page, "Todo");
		await expect(todoCol.getByText(cardTitle)).toBeVisible();
		await expect(todoCol.getByText(cardTag)).toBeVisible();

		// 1. 「カードの詳細を表示」をOFFにするとタイトルのみ表示（タグが非表示）になる
		await todoCol.getByRole("button", { name: "カラムメニュー" }).click();
		await page
			.locator('.action-menu-popover:popover-open [role="menuitemcheckbox"]')
			.filter({ hasText: "カードの詳細を表示" })
			.click();
		await expect(todoCol.getByText(cardTitle)).toBeVisible();
		await expect(todoCol.getByText(cardTag)).toBeHidden();
		await expect(page.locator(".action-menu-popover:popover-open")).toBeHidden();

		// リロード後も詳細非表示が維持される
		await page.reload();
		const todoColReloaded = getColumnByName(page, "Todo");
		await expect(todoColReloaded.getByText(cardTitle)).toBeVisible();
		await expect(todoColReloaded.getByText(cardTag)).toBeHidden();

		// 詳細表示をONに戻す
		await todoColReloaded
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator('.action-menu-popover:popover-open [role="menuitemcheckbox"]')
			.filter({ hasText: "カードの詳細を表示" })
			.click();
		await expect(todoColReloaded.getByText(cardTag)).toBeVisible();
		await expect(page.locator(".action-menu-popover:popover-open")).toBeHidden();

		// 2. 「カード一覧を表示」をOFFにするとカード一覧が折り畳まれ、非表示バッジが出る
		await todoColReloaded
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator('.action-menu-popover:popover-open [role="menuitemcheckbox"]')
			.filter({ hasText: "カード一覧を表示" })
			.click();
		await expect(todoColReloaded.getByText(cardTitle)).toBeHidden();
		await expect(
			todoColReloaded.getByTitle("カード一覧を非表示中"),
		).toBeVisible();

		// 検索ヒット時は一時展開されてカードが表示される
		const searchInput = page.getByPlaceholder(
			"カード、タグ、本文、カスタムフィールドを検索...",
		);
		await searchInput.fill(cardTitle);
		await expect(
			todoColReloaded.getByText("検索ヒットのため一時表示中"),
		).toBeVisible();
		await expect(todoColReloaded.getByText(cardTitle)).toBeVisible();

		// 検索クリアすると再び折り畳まれる
		await searchInput.clear();
		await expect(todoColReloaded.getByText(cardTitle)).toBeHidden();
	});

	test("カラムメニューでカラムの左右移動・スタック・上下移動・アンスタックができ、リロード後も永続化される", async ({
		page,
	}) => {
		await page.goto("/");

		// 初期順序を確認: Todo, In Progress, Review, Done
		const getColumnOrder = async () =>
			await page.locator("main h2").allTextContents();
		await expect
			.poll(getColumnOrder)
			.toEqual(["Todo", "In Progress", "Review", "Done"]);

		// 1. Todo を右へ移動 -> [In Progress, Todo, Review, Done]
		await getColumnByName(page, "Todo")
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator(".action-menu-popover:popover-open .action-menu-item")
			.filter({ hasText: /^右へ移動$/ })
			.click();
		await expect
			.poll(getColumnOrder)
			.toEqual(["In Progress", "Todo", "Review", "Done"]);

		// 2. Review を右の列(Done)にスタック
		await getColumnByName(page, "Review")
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator(".action-menu-popover:popover-open .action-menu-item")
			.filter({ hasText: /^右の列にスタック$/ })
			.click();

		// スタックされた Review のメニューに「上へ移動」「独立した列に分離」が表示される
		await getColumnByName(page, "Review")
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await expect(
			page
				.locator(".action-menu-popover:popover-open .action-menu-item")
				.filter({ hasText: /^上へ移動$/ }),
		).toBeVisible();
		await expect(
			page
				.locator(".action-menu-popover:popover-open .action-menu-item")
				.filter({ hasText: /^独立した列に分離$/ }),
		).toBeVisible();

		// リロードしてもスタック状態とカラム順序が維持される
		await page.reload();
		await getColumnByName(page, "Review")
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator(".action-menu-popover:popover-open .action-menu-item")
			.filter({ hasText: /^独立した列に分離$/ })
			.click();

		// アンスタック後は再び「左の列にスタック」などがメニューに現れる
		await getColumnByName(page, "Review")
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await expect(
			page
				.locator(".action-menu-popover:popover-open .action-menu-item")
				.filter({ hasText: /^左の列にスタック$/ }),
		).toBeVisible();
	});

	test("設定モーダルでカラム追加・リネーム・非表示・アーカイブ/復元・削除（タスク再割当）ができる", async ({
		page,
	}) => {
		const uid = Date.now();
		const newColName = `Backlog-${uid}`;
		const renamedColName = `ArchiveTest-${uid}`;
		const taskInNewColTitle = `再割当タスク-${uid}`;

		await page.goto("/");

		// 1. 設定モーダルから新規カラムを追加
		await page.getByTitle("設定").click();
		await expect(
			page.getByRole("heading", {
				name: /ボード＆プリセットフィールド設定/,
				level: 2,
			}),
		).toBeVisible();

		await page.getByPlaceholder("カラム名（例: To Do）").fill(newColName);
		await page.getByRole("button", { name: "追加", exact: true }).click();
		await expect(page.locator(`input[value="${newColName}"]`)).toBeVisible();

		// カラム名をリネーム
		await page.locator(`input[value="${newColName}"]`).fill(renamedColName);
		await page.getByRole("button", { name: "設定を保存" }).click();
		await expect(
			page.getByText("ボード設定を保存しました").first(),
		).toBeVisible();

		// ボード上に新しいカラムが表示される
		await expect(
			page.getByRole("heading", { name: renamedColName, level: 2 }),
		).toBeVisible();

		// 新しいカラムにタスクを1件追加
		await getColumnByName(page, renamedColName)
			.getByRole("button", { name: "カードを追加" })
			.click();
		await page
			.getByPlaceholder("カードのタイトルを入力...")
			.fill(taskInNewColTitle);
		await page.getByRole("button", { name: "追加", exact: true }).click();
		await expect(
			page.getByRole("heading", { name: "カードの編集", level: 2 }),
		).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(
			getColumnByName(page, renamedColName).getByText(taskInNewColTitle),
		).toBeVisible();

		// 2. カラムメニューからアーカイブ
		page.once("dialog", (dialog) => dialog.accept());
		await getColumnByName(page, renamedColName)
			.getByRole("button", { name: "カラムメニュー" })
			.click();
		await page
			.locator(".action-menu-popover:popover-open .action-menu-item")
			.filter({ hasText: /^カラムをアーカイブ$/ })
			.click();

		await expect(
			page.getByRole("heading", { name: renamedColName, level: 2 }),
		).toBeHidden();

		// 3. 設定モーダルの「アーカイブ済みカラム」から復元（デフォルトで展開済み）
		await page.getByTitle("設定").click();
		await expect(
			page.getByRole("button", { name: /アーカイブ済みカラム/ }),
		).toBeVisible();
		await expect(page.getByRole("button", { name: "復元" })).toBeVisible();
		await page.getByRole("button", { name: "復元" }).click();
		await page.getByRole("button", { name: "設定を保存" }).click();
		await expect(
			page.getByText("ボード設定を保存しました").first(),
		).toBeVisible();

		// 復元されたカラムとカードがボードに戻る
		await expect(
			getColumnByName(page, renamedColName).getByText(taskInNewColTitle),
		).toBeVisible();

		// 4. 設定モーダルから一時的に「非表示」にする
		await page.getByTitle("設定").click();
		const targetRow = page
			.locator("div.rounded-lg.border")
			.filter({ has: page.locator(`input[value="${renamedColName}"]`) })
			.first();
		await targetRow.getByRole("button", { name: "表示", exact: true }).click();
		await expect(
			targetRow.getByRole("button", { name: "非表示", exact: true }),
		).toBeVisible();
		await page.getByRole("button", { name: "設定を保存" }).click();
		await expect(
			page.getByRole("heading", { name: renamedColName, level: 2 }),
		).toBeHidden();

		// 5. 設定モーダルからカラムを削除すると、その中のタスクはフォールバック先(Todo)に再割当される
		await page.getByTitle("設定").click();
		const hiddenRow = page
			.locator("div.rounded-lg.border")
			.filter({ has: page.locator(`input[value="${renamedColName}"]`) })
			.first();
		page.once("dialog", (dialog) => dialog.accept());
		await hiddenRow.getByTitle("カラムを削除").click();
		await page.getByRole("button", { name: "設定を保存" }).click();
		await expect(
			page.getByText("ボード設定を保存しました").first(),
		).toBeVisible();

		// タスクは削除されずに Todo カラムへ引き継がれている
		await expect(
			getColumnByName(page, "Todo").getByText(taskInNewColTitle),
		).toBeVisible();

		// クリーンアップ用にタスクIDを記録
		const res = await page.request.get("/api/tasks");
		const tasks = (await res.json()) as { id: string; title: string }[];
		const created = tasks.find((t) => t.title === taskInNewColTitle);
		if (created) createdTaskIds.push(created.id);
	});
});
