import { expect, test } from "@playwright/test";

import { addRecipe, choose, closeMenu, emptyKitchen } from "./kitchen";

test.afterEach(({ request }) => emptyKitchen(request));

test("changes a recipe while it is being cooked, and takes it back", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen", [["Ramen noodles", 200, "g"], ["Eggs", 2, "pcs"]]);
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  await page.goto(`/#cook/${id}`);
  await page.getByRole("group", { name: "Step 2" }).getByRole("button", { name: "Start timer" }).click();

  await choose(page, "Edit recipe");
  await page.getByRole("textbox", { name: "Title", exact: true }).fill("Our Ramen");
  await page.getByRole("textbox", { name: "Amount of Ramen noodles" }).fill("a lot");
  await page.getByRole("button", { name: "Save recipe" }).first().click();
  await expect(page.getByRole("alert")).toContainText("Ramen noodles: “a lot” is not a number");
  await page.getByRole("textbox", { name: "Amount of Ramen noodles" }).fill("250");
  await page.getByRole("button", { name: "Remove Eggs" }).click();
  await page.getByRole("button", { name: "Add an ingredient" }).click();
  await page.getByRole("textbox", { name: "Name of Ingredient 2" }).fill("Chili oil");
  await page.getByRole("textbox", { name: "Amount of Chili oil" }).fill("10");
  await page.getByRole("button", { name: "Unit of Chili oil: g" }).click();
  await page.getByRole("button", { name: "Add a step" }).click();
  const added = page.getByRole("group", { name: "Edit step 3" });
  await added.getByRole("textbox", { name: "Step title" }).fill("Fry the tofu");
  await added.getByRole("textbox", { name: "Timer in minutes" }).fill("1.5");
  await added.getByRole("button", { name: "Move up" }).click();
  await page.getByRole("button", { name: "Save recipe" }).first().click();

  await expect(page.getByRole("heading", { name: "Our Ramen" })).toBeVisible();
  await expect(page.getByText("250 g")).toBeVisible();
  await expect(page.getByText("10 ml")).toBeVisible();
  await expect(page.getByText("Eggs")).toBeHidden();
  await expect(page.getByRole("group", { name: "Step 2" })).toContainText("Fry the tofu");
  await expect(page.getByRole("group", { name: "Step 2" }).getByRole("timer")).toHaveText("01:30");
  const broth = page.getByRole("group", { name: "Step 3" });
  await expect(broth).toContainText("Simmer broth");
  await expect(broth.getByRole("timer")).toHaveText(/^02:\d\d$/); // it has been running all the time

  await page.getByRole("button", { name: "Undo the last change" }).click();
  await expect(page.getByRole("heading", { name: "Miso Ramen" })).toBeVisible();
  await expect(page.getByText("Eggs")).toBeVisible();
  await expect(page.getByRole("button", { name: "Undo the last change" })).toBeDisabled();
  await page.getByRole("button", { name: "Redo the change" }).click();
  await expect(page.getByRole("heading", { name: "Our Ramen" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Step 3" }).getByRole("timer")).toHaveText(/^02:\d\d$/);
  await expect(page.getByRole("button", { name: "Redo the change" })).toBeDisabled();
});

test("a locked recipe cannot be changed, but the dish can become a new one", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen");
  await page.goto(`/#cook/${id}`);
  const lock = page.getByRole("button", { name: "Lock recipe" });
  const unlock = page.getByRole("button", { name: "Unlock recipe" });
  const remove = page.getByRole("button", { name: "Delete recipe" });
  await expect(remove).toBeVisible();
  await lock.click();
  await expect(unlock).toBeVisible();
  await page.reload();
  await expect(unlock).toBeVisible();
  await expect(remove).toBeHidden();
  await page.getByRole("button", { name: "More", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Full recipe" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Edit recipe" })).toBeHidden();
  await closeMenu(page);

  await page.getByRole("button", { name: "Start cooking" }).click();
  await page.getByRole("button", { name: "Finish" }).click();
  await page.getByRole("textbox", { name: "Name of the new recipe" }).fill("Miso Ramen for guests");
  await page.getByRole("button", { name: "Finish without logging" }).click();
  await page.goto("/#cook");
  await expect(page.getByRole("link", { name: "Miso Ramen for guests" })).toBeVisible();

  await page.getByRole("link", { name: "Miso Ramen", exact: true }).click();
  await unlock.click();
  await expect(lock).toBeVisible();
  await choose(page, "Edit recipe");
  await expect(page.getByRole("textbox", { name: "Title", exact: true })).toHaveValue("Miso Ramen");
});
