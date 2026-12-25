import { expect, test } from "@playwright/test";

test("moves between all five tabs and keeps the tab after a reload", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("tab")).toHaveCount(5);
  await expect(page.getByRole("tab", { name: "Home" })).toHaveAttribute("aria-selected", "true");

  for (const [tab, heading] of [
    ["Cook", "Cook"],
    ["Macros", "Macros"],
    ["Media", "Media & Drops"],
    ["Fridge", "Virtual Fridge"],
  ] as const) {
    await page.getByRole("tab", { name: tab }).click();
    await expect(page.getByRole("heading", { name: heading })).toBeVisible();
  }
  await page.reload();
  await expect(page.getByRole("heading", { name: "Virtual Fridge" })).toBeVisible();
});

test("shows the live connection and recovers when it drops", async ({ page, context }) => {
  await page.goto("/");
  await expect(page.getByRole("status")).toHaveText("Live");
  await page.route("**/api/events", (route) => route.abort());
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect(page.getByRole("status")).toHaveText("Offline");
  await context.unrouteAll();
  await page.unrouteAll();
  await expect(page.getByRole("status")).toHaveText("Live");
});

for (const width of [640, 1024, 1440]) {
  test(`fits a ${width}px wide screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 768 });
    await page.goto("/");
    const nav = page.getByRole("tablist");
    await expect(nav).toBeInViewport({ ratio: 1 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}
