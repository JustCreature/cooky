import { expect, test } from "@playwright/test";

test.afterEach(({ request }) => request.delete("/api/music/connection"));

test("connects Spotify and controls the music", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Connect Spotify" }).click();
  const bar = page.getByRole("banner");
  await expect(bar).toContainText("Feeling Good");
  await expect(bar).toContainText("Nina Simone · Living Room TV");

  await bar.getByRole("button", { name: "Play" }).click();
  await expect(bar.getByRole("button", { name: "Pause" })).toBeVisible();
  await bar.getByRole("button", { name: "Next track" }).click();
  await expect(bar).toContainText("Sinnerman");

  const saved = page.waitForResponse((response) => response.url().endsWith("/api/music/volume"));
  await bar.getByLabel("Volume").fill("70");
  expect((await saved).status()).toBe(204);
  await expect(bar.getByLabel("Volume")).toHaveValue("70");

  await bar.getByRole("button", { name: "Choose speaker" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "iPad" }).click();
  await expect(bar).toContainText("Nina Simone · iPad");

  await bar.getByRole("button", { name: "Choose speaker" }).click();
  await page.getByRole("button", { name: "Disconnect Spotify" }).click();
  await expect(page.getByRole("button", { name: "Connect Spotify" })).toBeVisible();
});

test("explains a failed sign-in once", async ({ page }) => {
  await page.goto("/api/music/callback?code=good&state=made-up");
  await expect(page.getByRole("alert")).toContainText("sign-in did not work");
  await expect(page).toHaveURL("/");
  await page.reload();
  await expect(page.getByRole("button", { name: "Connect Spotify" })).toBeVisible();
  await expect(page.getByRole("alert")).toBeHidden();
  await page.goto("/?music=unknown"); // where the server sends an account that Spotify refuses
  await expect(page.getByRole("alert")).toContainText("User Management");
  await expect(page).toHaveURL("/");
});
