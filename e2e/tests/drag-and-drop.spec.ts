import { expect, test } from "@playwright/test";
import {
	cleanupTasks,
	createTaskViaApi,
	getCardByTitle,
	getColumnByName,
} from "./helpers";

async function dragByMouse(
	page: import("@playwright/test").Page,
	from: { x: number; y: number },
	to: { x: number; y: number },
) {
	await page.mouse.move(from.x, from.y);
	await page.mouse.down();
	// PointerSensor activationConstraint を超えるため少し動かす
	await page.mouse.move(from.x + 10, from.y + 10, { steps: 5 });
	await page.mouse.move(to.x, to.y, { steps: 20 });
	await page.mouse.up();
}

test.describe("ドラッグ＆ドロップによるカード移動と並び替え", () => {
	const createdTaskIds: string[] = [];

	test.afterEach(async ({ page }) => {
		await cleanupTasks(page, createdTaskIds);
		createdTaskIds.length = 0;
	});

	test("カードを別カラムへドラッグ＆ドロップで移動でき、リロード後も永続化される", async ({
		page,
	}) => {
		const uid = Date.now();
		const dragTitle = `DnDカラム移動 ${uid}`;

		const task = await createTaskViaApi(page, {
			title: dragTitle,
			column_id: "col-todo",
		});
		createdTaskIds.push(task.id);

		await page.goto("/");

		const sourceCard = getCardByTitle(page, dragTitle);
		const targetColumn = getColumnByName(page, "Review");

		await expect(
			getColumnByName(page, "Todo").getByText(dragTitle),
		).toBeVisible();

		const srcBox = await sourceCard.boundingBox();
		const dstBox = await targetColumn.boundingBox();
		expect(srcBox).not.toBeNull();
		expect(dstBox).not.toBeNull();
		if (!srcBox || !dstBox) return;

		await dragByMouse(
			page,
			{ x: srcBox.x + srcBox.width / 2, y: srcBox.y + srcBox.height / 2 },
			{ x: dstBox.x + dstBox.width / 2, y: dstBox.y + 120 },
		);

		await expect(targetColumn.getByText(dragTitle)).toBeVisible();
		await expect(
			getColumnByName(page, "Todo").getByText(dragTitle),
		).toBeHidden();

		// リロード後も Review カラムに永続化されている
		await page.reload();
		await expect(
			getColumnByName(page, "Review").getByText(dragTitle),
		).toBeVisible();
	});

	test("同一カラム内でカードの順序をドラッグ＆ドロップで入れ替えられ、リロード後も永続化される", async ({
		page,
	}) => {
		const uid = Date.now();
		const firstTitle = `DnD順序A ${uid}`;
		const secondTitle = `DnD順序B ${uid}`;

		const t1 = await createTaskViaApi(page, {
			title: firstTitle,
			column_id: "col-review",
		});
		const t2 = await createTaskViaApi(page, {
			title: secondTitle,
			column_id: "col-review",
		});
		createdTaskIds.push(t1.id, t2.id);

		await page.goto("/");
		const reviewCol = getColumnByName(page, "Review");
		const cardA = getCardByTitle(page, firstTitle);
		const cardB = getCardByTitle(page, secondTitle);
		await expect(cardA).toBeVisible();
		await expect(cardB).toBeVisible();

		const getTitlesInReview = async () =>
			(await reviewCol.locator("h3").allTextContents()).filter(
				(t) => t === firstTitle || t === secondTitle,
			);

		const beforeOrder = await getTitlesInReview();
		expect(beforeOrder).toHaveLength(2);
		const [topTitle, bottomTitle] = beforeOrder;

		const topBox = await getCardByTitle(page, topTitle).boundingBox();
		const bottomBox = await getCardByTitle(page, bottomTitle).boundingBox();
		expect(topBox).not.toBeNull();
		expect(bottomBox).not.toBeNull();
		if (!topBox || !bottomBox) return;

		// 下のカードを上のカードの上端付近へドラッグして順序を入れ替える
		await dragByMouse(
			page,
			{
				x: bottomBox.x + bottomBox.width / 2,
				y: bottomBox.y + bottomBox.height / 2,
			},
			{ x: topBox.x + topBox.width / 2, y: topBox.y + 8 },
		);

		await expect.poll(getTitlesInReview).toEqual([bottomTitle, topTitle]);

		// リロード後も入れ替わった順序が維持される
		await page.reload();
		await expect.poll(getTitlesInReview).toEqual([bottomTitle, topTitle]);
	});
});
