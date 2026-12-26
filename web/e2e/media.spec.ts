import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("adds a YouTube video and turns it into a recipe", async ({ page }) => {
  await page.route("https://www.youtube-nocookie.com/**", (route) => route.fulfill({ contentType: "text/html", body: "player" }));
  await page.goto("/#media");
  await page.getByLabel("Video link").fill("https://example.com/video");
  await page.getByLabel("Video link").press("Enter");
  await expect(page.getByRole("alert")).toContainText("not a link to a YouTube video");

  await page.getByLabel("Video link").fill("https://youtu.be/dQw4w9WgXcQ");
  await page.getByLabel("Video link").press("Enter");
  await expect(page.getByRole("heading", { name: "Miso Ramen · J-Kitchen" })).toBeVisible();
  await expect(page.locator("iframe")).toHaveAttribute("src", /\/embed\/dQw4w9WgXcQ\?/);
  await page.getByRole("button", { name: "Turn into recipe" }).click();
  await expect(page.getByRole("heading", { name: "Tofu Ramen" })).toBeVisible();
});

test("plays a downloaded reel with the big buttons", async ({ page }) => {
  await page.goto("/#media");
  await page.getByLabel("Video link").fill("https://www.instagram.com/reel/Cx1/");
  await page.getByRole("button", { name: "Add video" }).click();
  await expect(page.getByRole("radio", { name: "Instagram Reels" })).toBeChecked();
  await expect(page.getByRole("heading", { name: "Garlic confit toast" })).toBeVisible();

  const video = page.locator("video");
  const at = () => video.evaluate((player: HTMLVideoElement) => player.currentTime);
  await page.getByRole("button", { name: "Play video" }).click();
  await expect.poll(at).toBeGreaterThan(0.2);
  await page.getByRole("button", { name: "Pause video" }).click();
  await page.getByRole("button", { name: "Forward 5 seconds" }).click();
  await expect.poll(at).toBeGreaterThan(5);
  await page.getByRole("button", { name: "Back 5 seconds" }).click();
  await expect.poll(at).toBeLessThan(5);
  await page.getByRole("button", { name: "Slow down" }).click();
  expect(await video.evaluate((player: HTMLVideoElement) => player.playbackRate)).toBe(0.75);

  await page.reload(); // the address remembers the video
  await expect(page.getByRole("heading", { name: "Garlic confit toast" })).toBeVisible();
  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Delete video" }).click();
  await expect(page.getByText("Nothing here yet")).toBeVisible();
});

const reel = {
  id: 1, platform: "instagram", url: "https://www.instagram.com/reel/Cx1/", title: "Instagram reel", caption: "Tonight?",
  has_video: false, download: "queued", recipe: "none", sender: "Alex", created_at: "2026-12-25T17:42:00Z",
};

test("offers the recipe only after the download", async ({ page }) => {
  await page.route("**/api/media", (route) => route.fulfill({ json: [reel] }));
  await page.goto("/#media/1");
  await expect(page.getByText("Downloading the reel…")).toBeVisible();
  await expect(page.getByRole("button", { name: "Turn into recipe" })).toBeDisabled();
});

test("shows a recipe in progress after a reload, and why one failed", async ({ page }) => {
  let state: object = { recipe: "queued" };
  await page.route("**/api/media", (route) => route.fulfill({ json: [{ ...reel, has_video: true, download: "none", ...state }] }));
  await page.goto("/#media/1");
  const button = page.getByRole("button", { name: "Turn into recipe" });
  await expect(page.getByLabel("Recipe progress")).toContainText("You can leave or reload this page");
  await expect(button).toBeDisabled();
  await page.reload();
  await expect(button).toBeDisabled();
  await expect(button).toContainText("Writing the recipe…");

  state = { recipe: "failed", recipe_error: "Gemini is overloaded" };
  await page.reload();
  await expect(page.getByLabel("Recipe problem")).toContainText("No recipe: Gemini is overloaded");
  await expect(button).toBeEnabled();

  state = { recipe: "none", recipe_id: 7 };
  await page.reload();
  await page.getByRole("button", { name: "Open recipe" }).click();
  await expect(page).toHaveURL(/#cook\/7$/);
});

test("opens only the recipe that was asked for here", async ({ page, request }) => {
  let state: object = {};
  await page.route("**/api/media", (route) => route.fulfill({ json: [{ ...reel, has_video: true, download: "none", ...state }] }));
  await page.route("**/api/media/1/recipe", (route) => {
    state = { recipe: "queued" };
    return route.fulfill({ status: 202 });
  });
  const publish = (id: string) => request.post("/api/media", { data: { url: `https://youtu.be/${id}` } }); // the page loads the videos again
  await page.goto("/#media/1");
  await page.getByRole("button", { name: "Turn into recipe" }).click();
  await expect(page.getByLabel("Recipe progress")).toBeVisible();
  state = { recipe: "failed", recipe_error: "Gemini is overloaded" };
  await publish("dQw4w9WgXc1");
  await expect(page.getByLabel("Recipe problem")).toBeVisible();
  state = { recipe: "none", recipe_id: 7 }; // somebody else has tried again
  await publish("dQw4w9WgXc2");
  await expect(page.getByRole("button", { name: "Open recipe" })).toBeVisible();
  await expect(page).toHaveURL(/#media\/1$/);
});

test("skips forward before the video has loaded", async ({ page }) => {
  await page.route("**/api/media", (route) => route.fulfill({ json: [{ ...reel, has_video: true, download: "none" }] }));
  await page.route("**/api/media/1/video", () => {}); // never answers
  await page.goto("/#media/1");
  await page.getByRole("button", { name: "Forward 5 seconds" }).click();
  expect(await page.locator("video").evaluate((player: HTMLVideoElement) => player.currentTime)).toBe(5);
});
