import { expect, test } from "@playwright/test";
import {
	type ApiBoardConfig,
	getBoardConfig,
	saveBoardConfig,
} from "./helpers";

test.describe("デザインテーマ設定", () => {
	let initialConfig: ApiBoardConfig | null = null;

	test.beforeEach(async ({ page }) => {
		initialConfig = await getBoardConfig(page);
	});

	test.afterEach(async ({ page }) => {
		if (initialConfig) {
			await saveBoardConfig(page, initialConfig);
			initialConfig = null;
		}
	});

	test("プリセットテーマとカスタムカラーパレットを適用でき、リロード後も永続化される", async ({
		page,
	}) => {
		await page.goto("/");

		// テーマ設定モーダルを開く
		await page.getByTitle("テーマ").click();
		await expect(
			page.getByRole("heading", { name: /デザインテーマ設定/, level: 2 }),
		).toBeVisible();

		// 1. プリセットテーマ「クリーンライト」を選択
		await page.getByRole("button", { name: /クリーンライト/ }).click();
		await expect(page.getByText("テーマを適用しました")).toBeVisible();
		await expect(
			page.getByRole("button", { name: /クリーンライト/ }),
		).toContainText("使用中");

		const getBgPrimary = () =>
			page.evaluate(() =>
				getComputedStyle(document.documentElement)
					.getPropertyValue("--bg-primary")
					.trim()
					.toLowerCase(),
			);

		await expect.poll(getBgPrimary).toBe("#f8fafc");

		// リロード後も「クリーンライト」が維持される
		await page.reload();
		await expect(
			page.getByRole("heading", { name: "LocalKanban", level: 1 }),
		).toBeVisible();
		await expect.poll(getBgPrimary).toBe("#f8fafc");

		// 2. カスタムカラーパレットを適用
		await page.getByTitle("テーマ").click();
		const colorInputs = page.locator('input[type="color"]');
		await colorInputs.nth(0).fill("#112233");
		await colorInputs.nth(1).fill("#223344");
		await colorInputs.nth(2).fill("#ff6600");
		await colorInputs.nth(3).fill("#eeeeee");

		await page.getByRole("button", { name: "カスタムテーマを適用" }).click();
		await expect(page.getByText("テーマを適用しました")).toBeVisible();

		await expect.poll(getBgPrimary).toBe("#112233");

		// 完了ボタンでモーダルを閉じる
		await page.getByRole("button", { name: "完了", exact: true }).click();
		await expect(
			page.getByRole("heading", { name: /デザインテーマ設定/, level: 2 }),
		).toBeHidden();

		// リロード後もカスタムテーマが維持される
		await page.reload();
		await expect(
			page.getByRole("heading", { name: "LocalKanban", level: 1 }),
		).toBeVisible();
		await expect.poll(getBgPrimary).toBe("#112233");
	});
});
