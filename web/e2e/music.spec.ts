import { expect, type Page, test } from "@playwright/test";

test.afterEach(async ({ request }) => {
  const { accounts } = await (await request.get("/api/music")).json();
  for (const { id } of accounts) await request.delete(`/api/music/accounts/${id}`);
});

/** Chooses an account on the page of Spotify. */
const continueAs = (page: Page, name: string) => page.getByRole("link", { name: `Continue as ${name}` }).click();

test("connects Spotify and controls the music", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Connect Spotify" }).click();
  await continueAs(page, "Alex");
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
});

test("remembers the accounts of the household", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Connect Spotify" }).click();
  await continueAs(page, "Alex");
  const bar = page.getByRole("banner");
  await bar.getByRole("button", { name: "Choose speaker" }).click();
  const speakers = page.getByRole("dialog", { name: "Play on" });
  await expect(speakers).toContainText("Account: Alex");
  await speakers.getByRole("button", { name: "Spotify accounts" }).click();
  await page.getByRole("button", { name: "Add an account" }).click();
  await continueAs(page, "Sam");

  const sheet = page.getByRole("dialog", { name: "Spotify accounts" });
  await bar.getByRole("button", { name: "Spotify accounts" }).click();
  await expect(sheet.getByRole("button", { name: "Sam (connected)" })).toBeVisible();
  await sheet.getByRole("button", { name: "Alex", exact: true }).click();
  await expect(sheet).toBeHidden();
  await bar.getByRole("button", { name: "Spotify accounts" }).click();
  await expect(sheet.getByRole("button", { name: "Alex (connected)" })).toBeVisible();

  await sheet.getByRole("button", { name: "Forget Alex" }).click();
  await expect(sheet.getByRole("button", { name: /Alex/ })).toHaveCount(0);
  await sheet.getByRole("button", { name: "Close", exact: true }).click();
  await bar.getByRole("button", { name: "Connect Spotify" }).click(); // Sam is still there, so nobody has to sign in
  await sheet.getByRole("button", { name: "Sam", exact: true }).click();
  await expect(bar).toContainText("Nina Simone");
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
