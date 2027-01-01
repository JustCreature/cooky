import { expect, test } from "@playwright/test";

import { addRecipe, choose, countBeeps, emptyKitchen, filterRecipes } from "./kitchen";

test.afterEach(({ request }) => emptyKitchen(request));

test("cooks a recipe with timers, from the library to the finished dish", async ({ page, request }) => {
  await addRecipe(request, "Miso Ramen");
  await page.goto("/#cook");
  await page.getByRole("link", { name: "Miso Ramen" }).click();
  await page.getByRole("button", { name: "Start cooking" }).click();

  await page.getByRole("group", { name: "Step 1" }).getByRole("button", { name: "Done" }).click();
  const broth = page.getByRole("group", { name: "Step 2" });
  await broth.getByRole("button", { name: "Start timer" }).click();
  await expect(broth.getByRole("timer")).toHaveText(/^02:5\d$/);
  await broth.getByRole("button", { name: "Remove one minute" }).click();
  await expect(page.getByRole("alert")).toBeHidden(); // it would cover the timer buttons here

  // The pill brings us back from any tab, and the server kept the timer through a reload.
  await page.getByRole("tab", { name: "Home" }).click();
  await expect(page.getByRole("alert")).toHaveText("Simmer broth: 2m left");
  await page.reload();
  await page.getByRole("button", { name: "Open active cooking: Miso Ramen" }).click();
  await expect(broth.getByRole("timer")).toHaveText(/^01:\d\d$/);

  await broth.getByRole("button", { name: "Done" }).click();
  await expect(broth.getByText(/^Actual 00:\d\d \/ Est 03:00$/)).toBeVisible();
  await page.getByRole("button", { name: "Finish" }).click();
  await page.getByRole("button", { name: "Finish without logging" }).click();
  await expect(page.getByRole("button", { name: /Open active cooking/ })).toBeHidden();
  await filterRecipes(page, "Cooked");
  await expect(page.getByRole("link", { name: "Miso Ramen" })).toBeVisible();
});

test("a timer that was not started keeps at least one minute", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen");
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  await page.goto(`/#cook/${id}`);
  const broth = page.getByRole("group", { name: "Step 2" });
  const remove = broth.getByRole("button", { name: "Remove one minute" });
  await remove.click();
  await expect(broth.getByRole("timer")).toHaveText("02:00");
  await remove.click();
  await expect(broth.getByRole("timer")).toHaveText("01:00");
  await expect(remove).toBeDisabled();
  await broth.getByRole("button", { name: "Add one minute" }).click();
  await expect(broth.getByRole("timer")).toHaveText("02:00");
  await expect(remove).toBeEnabled();
  await expect(page.getByRole("button", { name: "Add one minute" })).toHaveCount(1); // not for step 1, which has no timer
});

test("the timer of a step beeps once when it is over", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen");
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  const { session } = (await (await request.get("/api/cooking/active")).json()) as { session: { timers: { id: number }[] } };
  const control = (data: object) => request.post(`/api/cooking/timers/${session.timers[1]?.id}`, { data });
  await control({ action: "start" });
  const beeps = await countBeeps(page);
  await page.goto("/");
  const pill = page.getByRole("button", { name: "Open active cooking: Miso Ramen" });
  await expect(pill).toContainText("02:");
  await page.getByRole("tab", { name: "Home" }).click(); // browsers play nothing before the first tap
  expect(await beeps()).toBe(0);

  await control({ action: "adjust", delta_sec: -176 });
  await expect(pill).toContainText("+00:0");
  expect(await beeps()).toBe(6);
  await control({ action: "pause" });
  await expect(pill).not.toContainText("+00:0");
  await control({ action: "start" });
  await expect(pill).toContainText("+00:0");
  expect(await beeps()).toBe(6);
  await control({ action: "adjust", delta_sec: 2 }); // more time means a second alarm
  await expect.poll(beeps).toBe(12);
});

test("switches to the full recipe and keeps favorites", async ({ page, request }) => {
  const id = await addRecipe(request, "Lemon Pasta");
  await addRecipe(request, "Tofu Bowl");
  await page.goto(`/#cook/${id}`);
  await choose(page, "Full recipe");
  await expect(page.getByRole("heading", { name: "Method" })).toBeVisible();
  await expect(page.getByText("200 g")).toBeVisible();

  await choose(page, "Add to favorites");
  await page.getByRole("tab", { name: "Cook" }).click();
  await filterRecipes(page, "Favorites");
  await expect(page.getByRole("heading", { name: "Favorites" })).toBeVisible();
  await expect(page.getByRole("link")).toHaveText([/Lemon Pasta/]);
});

test("plans recipes, filters what they need, and takes them off again", async ({ page, request }) => {
  await addRecipe(request, "Miso Ramen", [["Ramen noodles", 200, "g"], ["Eggs", 2, "pcs"]]);
  await addRecipe(request, "Carbonara", [["Eggs", 3, "pcs"], ["Bacon", 100, "g"]]);
  await request.post("/api/shopping", { data: { name: "Foil" } });
  for (const title of ["Miso Ramen", "Carbonara"]) {
    await page.goto("/#cook");
    await page.getByRole("link", { name: title }).click();
    await page.getByRole("button", { name: "Plan", exact: true }).click();
    await expect(page.getByRole("button", { name: "Take off the plan" })).toBeVisible();
  }
  await page.getByRole("tab", { name: "Fridge" }).click();
  const goods = page.getByRole("button", { name: /^Remove .* from the list$/ });
  await expect(goods).toHaveCount(4);
  const eggs = page.getByRole("checkbox", { name: "Eggs" });
  await expect(eggs).toContainText("2 pcs for Miso Ramen · 3 pcs for Carbonara");

  const filter = page.getByRole("group", { name: "Only for" });
  await filter.getByRole("checkbox", { name: "Miso Ramen" }).click();
  await expect(goods).toHaveCount(2);
  await expect(eggs).toContainText(/2 pcs for Miso Ramen$/);
  await filter.getByRole("checkbox", { name: "Carbonara" }).click();
  await expect(goods).toHaveCount(3); // no foil
  await eggs.click(); // for both
  await expect(eggs).toBeChecked();
  await expect(page.getByRole("group", { name: "Eggs", exact: true })).toHaveCount(1); // one product in the fridge

  await page.getByRole("tab", { name: "Cook" }).click();
  await filterRecipes(page, "Planned");
  await expect(page.getByRole("link")).toHaveCount(2);
  await page.getByRole("link", { name: "Carbonara" }).click();
  await page.getByRole("button", { name: "Take off the plan" }).click();
  await expect(page.getByRole("button", { name: "Plan", exact: true })).toBeVisible(); // the recipe stays
  await page.getByRole("tab", { name: "Fridge" }).click();
  await expect(page.getByRole("checkbox", { name: "Bacon" })).toBeHidden();
  await expect(page.getByRole("checkbox", { name: "Ramen noodles" })).toBeVisible();
});

test("forgets the filter when a recipe needs nothing any more", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen", [["Ramen noodles", 200, "g"]]);
  await request.patch(`/api/recipes/${id}`, { data: { is_planned: true } });
  await request.post("/api/shopping", { data: { name: "Foil" } });
  await page.goto("/#fridge");
  await page.getByRole("group", { name: "Only for" }).getByRole("checkbox", { name: "Miso Ramen" }).click();
  const foil = page.getByRole("checkbox", { name: "Foil" });
  await expect(foil).toBeHidden();
  const noodles = page.getByRole("checkbox", { name: "Ramen noodles" });
  await noodles.click();
  await expect(noodles).toBeChecked();
  await expect(foil).toBeVisible();
  await noodles.click(); // not in the store after all
  await expect(noodles).not.toBeChecked();
  await expect(foil).toBeVisible();
});

test("a second dish cannot replace the one on the stove", async ({ page, request }) => {
  const first = await addRecipe(request, "Miso Ramen");
  const second = await addRecipe(request, "Tofu Bowl");
  await request.post("/api/cooking/start", { data: { recipe_id: first } });
  await page.goto(`/#cook/${second}`);
  await page.getByRole("button", { name: "Start cooking" }).click();
  await expect(page.getByRole("alert")).toContainText("finish cooking Miso Ramen first");
});

test("logs the finished meal for both people and updates the fridge", async ({ page, request }) => {
  const noodles = {
    name: "Ramen noodles", category: "pantry", stock_status: "have", default_unit: "g", kcal_100g: 350, protein_100g: 11, fat_100g: 2, carbs_100g: 70,
    quantity: 500, package_quantity: 500,
  };
  await request.post("/api/fridge/products", { data: noodles });
  const id = await addRecipe(request, "Miso Ramen");
  await page.goto("/#cook");
  await filterRecipes(page, "From fridge");
  await page.getByRole("link", { name: "Miso Ramen" }).click();
  await expect(page.getByText("350 kcal · 11 g protein per serving")).toBeVisible();
  await request.post("/api/cooking/start", { data: { recipe_id: id } });

  const grams = page.getByLabel("Grams of Ramen noodles");
  await expect(grams).toHaveValue("200");
  await grams.fill("0");
  await grams.press("Enter");
  await expect(page.getByRole("alert")).toContainText("Tap ✕ if Ramen noodles was not used");
  await expect(grams).toHaveValue("200");
  await grams.fill("400");
  await grams.press("Enter");
  await expect(page.getByText("Total 1400 kcal")).toBeVisible();

  await page.getByRole("button", { name: "Finish" }).click();
  await page.getByLabel("Share of Person 1 in percent").fill("60");
  await expect(page.getByText("Person 1 60% (840 kcal)")).toBeVisible();
  await page.getByRole("radio", { name: "Dinner" }).click();
  await page.getByRole("button", { name: "Finish & log meal" }).click();

  const ranOut = page.getByRole("dialog", { name: "Is anything low or out?" });
  await expect(ranOut).toContainText("Ramen noodles · 100 g"); // 400 g were used
  await expect(ranOut.getByRole("radio", { name: "Low" })).toBeChecked();
  await ranOut.getByRole("radio", { name: "Out" }).click();
  await expect(ranOut.getByRole("radio", { name: "Out" })).toBeChecked();
  await ranOut.getByRole("button", { name: "Done" }).click();
  await page.getByRole("tab", { name: "Macros" }).click();
  await expect(page.getByRole("group", { name: "Dinner" })).toContainText("840 kcal");
});

test("logs a meal before anybody knows its calories", async ({ page, request }) => {
  const id = await addRecipe(request, "Miso Ramen"); // nothing of it is in the fridge
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  await page.goto(`/#cook/${id}`);
  await page.getByRole("button", { name: "Finish" }).click();
  await expect(page.getByText("Nobody knows the calories yet")).toBeVisible();
  await page.getByRole("radio", { name: "Dinner" }).click();
  await page.getByRole("button", { name: "Finish & log meal" }).click();
  await expect(page.getByRole("dialog", { name: "Finish Miso Ramen" })).toBeHidden();
  await page.getByRole("tab", { name: "Macros" }).click();
  await expect(page.getByRole("group", { name: "Dinner" })).toContainText("Miso Ramen");
});

test("shows nutrition entered while cooking and asks about what was used in the end", async ({ page, request }) => {
  const add = async (name: string, kcal: number, source: string) => {
    const data = { name, source, category: "pantry", stock_status: "have", default_unit: "g", kcal_100g: kcal, protein_100g: 0, fat_100g: 0, carbs_100g: 0 };
    const { id } = (await (await request.post("/api/fridge/products", { data })).json()) as { id: number };
    return { path: `/api/fridge/products/${id}`, id, data };
  };
  const noodles = await add("Ramen noodles", 0, "shopping"); // nobody has entered its nutrition yet
  const tofu = await add("Tofu", 144, "manual");
  const id = await addRecipe(request, "Miso Ramen");
  await request.post("/api/cooking/start", { data: { recipe_id: id } });
  await page.goto(`/#cook/${id}`);
  await expect(page.getByText("No nutrition yet")).toBeVisible();
  await request.put(noodles.path, { data: { ...noodles.data, kcal_100g: 350, source: "manual" } });
  await expect(page.getByText("Total 700 kcal")).toBeVisible();

  // Another screen changes the dish while this one is finishing it.
  await page.getByRole("button", { name: "Finish" }).click();
  await expect(page.getByText("The dish has 700 kcal")).toBeVisible();
  await request.delete(noodles.path);
  await request.post("/api/cooking/used", { data: { product_id: tofu.id, amount: 100 } });
  await expect(page.getByText("The dish has 844 kcal")).toBeVisible();
  await page.getByRole("button", { name: "Finish without logging" }).click();
  const ranOut = page.getByRole("dialog", { name: "Is anything low or out?" });
  await expect(ranOut).toContainText("Tofu");
  await expect(ranOut).not.toContainText("Ramen noodles");
});
