import { expect, test } from "@playwright/test";

test("shows the clock and weather", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("timer")).toHaveText(/^\d\d:\d\d$/);
  await expect(page.getByLabel("Weather")).toHaveText("8°CCloudy");
});

test("a task added on one screen appears on another and can be checked and deleted", async ({ page, context }) => {
  const phone = await context.newPage();
  await Promise.all([page.goto("/"), phone.goto("/")]);
  await expect(phone.getByRole("status", { name: "Live" })).toBeVisible();

  await page.getByLabel("New task").fill("Pre-soak ramen eggs");
  await page.getByLabel("New task").press("Enter");
  const onPhone = phone.getByRole("checkbox", { name: "Pre-soak ramen eggs" });
  await expect(onPhone).not.toBeChecked();
  await onPhone.click();
  await expect(page.getByRole("checkbox", { name: "Pre-soak ramen eggs" })).toBeChecked();

  await page.getByRole("button", { name: "Delete Pre-soak ramen eggs" }).click();
  await expect(onPhone).toBeHidden();
});

test("an impatient double click adds one task", async ({ page }) => {
  let requests = 0;
  await page.route("**/api/home/items", async (route) => {
    requests++;
    await new Promise((resolve) => setTimeout(resolve, 300)); // both clicks happen before the answer
    await route.continue();
  });
  await page.goto("/");
  await page.getByLabel("New task").fill("Sharpen knives");
  await page.getByRole("button", { name: "Add task" }).dblclick();
  await expect(page.getByRole("checkbox", { name: "Sharpen knives" })).toHaveCount(1);
  await expect(page.getByLabel("New task")).toHaveValue("");
  expect(requests).toBe(1);
  await page.getByRole("button", { name: "Delete Sharpen knives" }).click();
});

test("adds a calendar event for today", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Add event" }).click();
  await expect(page.getByRole("button", { name: "Save event" })).toBeDisabled();
  await page.getByLabel("Event title").fill("Ramen night");
  await page.getByLabel("Event time").evaluate((input: HTMLInputElement) => input.value.slice(0, 11)).then((day) =>
    page.getByLabel("Event time").fill(`${day}19:30`),
  );
  await page.getByRole("button", { name: "Save event" }).click();
  await expect(page.getByText("Ramen night")).toBeVisible();
  await expect(page.getByText("19:30")).toBeVisible();
  await page.getByRole("button", { name: "Delete Ramen night" }).click();
});

test("shows when an event from yesterday ends", async ({ page }) => {
  const end = new Date();
  end.setHours(0, 30, 0, 0);
  const begin = new Date(end.getTime() - 3 * 3_600_000);
  const train = { id: 0, type: "calendar", title: "Night train", is_completed: false, read_only: true };
  await page.route("**/api/home", (route) =>
    route.fulfill({ json: { events: [{ ...train, due_at: begin.toISOString(), ends_at: end.toISOString() }], tasks: [] } }),
  );
  await page.goto("/");
  await expect(page.getByText("Night train")).toBeVisible();
  await expect(page.getByText("until 00:30")).toBeVisible();
});
