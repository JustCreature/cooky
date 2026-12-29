import { expect, test } from "@playwright/test";

test("moves between all five tabs and keeps the tab after a reload", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("tab")).toHaveCount(5);
  await expect(page.getByRole("tab", { name: "Home" })).toHaveAttribute("aria-selected", "true");

  for (const [tab, heading] of [
    ["Cook", "Recipes"],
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
  const live = page.getByRole("status", { name: "Live" });
  await expect(live).toBeVisible();
  await page.route("**/api/events", (route) => route.abort());
  await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await expect(page.getByRole("status", { name: "Offline" })).toHaveText("Offline"); // a red dot alone says too little
  await context.unrouteAll();
  await page.unrouteAll();
  await expect(live).toBeVisible();
});

for (const width of [390, 640, 1024, 1440]) {
  test(`fits a ${width}px wide screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 768 });
    await page.goto("/");
    const nav = page.getByRole("tablist");
    await expect(nav).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole("banner").getByRole("status")).toBeInViewport({ ratio: 1 });
    const assistant = page.getByRole("switch", { name: "Assistant" });
    await expect(assistant).toBeInViewport({ ratio: 1 });
    expect((await assistant.boundingBox())?.width).toBeGreaterThanOrEqual(44);
    const timers = await page.getByRole("button", { name: "Timers" }).boundingBox();
    const status = await page.getByRole("banner").getByRole("status").boundingBox();
    expect(timers?.width).toBe(44);
    expect(status && timers && status.x - timers.x - timers.width).toBeGreaterThanOrEqual(0); // nothing lies on top of each other
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  });
}

test("keeps clear of the iPad's status bar and home indicator", async ({ page, context }) => {
  await page.goto("/");
  const cdp = await context.newCDPSession(page);
  await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { top: 24, bottom: 20 } });
  await expect.poll(async () => (await page.getByRole("banner").boundingBox())?.y).toBe(24);
  const nav = await page.getByRole("tablist").boundingBox();
  expect(nav && nav.y + nav.height).toBeLessThanOrEqual(768 - 20);
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(768);
});
