import { expect, test } from "@playwright/test";

import { emptyKitchen } from "./kitchen";

test.beforeEach(({ request }) => emptyKitchen(request));
test.afterEach(({ request }) => emptyKitchen(request));

test("adds a product, filters it and runs out of it", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  await form.getByLabel("Product name").fill("Free-range eggs");
  await form.getByRole("radio", { name: "Protein" }).click();
  await form.getByRole("radio", { name: "Pieces" }).click();
  await form.getByLabel("Kcal").fill("155");
  await form.getByLabel("Protein", { exact: true }).last().fill("12,6");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toContainText("how much one piece weighs");
  await form.getByLabel("Grams per piece").fill("60g");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toContainText("Grams per piece: “60g” is not a number");
  await form.getByLabel("Grams per piece").fill("60");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();

  const eggs = page.getByRole("group", { name: "Free-range eggs" });
  await expect(eggs).toContainText("155 kcal · P 12.6 F 0 C 0");
  await eggs.getByRole("radio", { name: "Out" }).click();
  const quantity = page.getByRole("group", { name: "Filter by quantity" });
  await quantity.getByRole("checkbox", { name: "Have" }).click();
  await expect(eggs).toBeHidden();
  await quantity.getByRole("checkbox", { name: "Out" }).click(); // as well
  await expect(eggs).toBeVisible();
  await quantity.getByRole("checkbox", { name: "Have" }).click();

  // Buying it again restocks the fridge.
  await eggs.getByRole("button", { name: "Put Free-range eggs on the shopping list" }).click();
  await page.getByRole("checkbox", { name: "Free-range eggs" }).click();
  await expect(eggs).toBeHidden(); // no longer "Out"
  await quantity.getByRole("checkbox", { name: "Out" }).click(); // without a choice, everything is there
  await expect(eggs.getByRole("radio", { name: "Have" })).toBeChecked();

  await page.getByRole("button", { name: "Clear bought items" }).click();
  await expect(page.getByText("Nothing to buy")).toBeVisible();
  page.on("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Edit Free-range eggs" }).click();
  await page.getByRole("button", { name: "Delete product" }).click();
  await expect(eggs).toBeHidden();
});

test("knows how much there is, and adds what is bought", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: /product$/ });
  await form.getByLabel("Product name").fill("Flour");
  const [home, size] = [form.getByLabel("Quantity at home"), form.getByLabel("Package size")];
  await home.fill("2 l");
  await size.fill("1 kg");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toHaveText("At home: “2 l” does not fit, enter for example 500 g or 1.5 kg");
  await home.fill("1,5 kg");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const flour = page.getByRole("group", { name: "Flour" });
  await expect(flour).toContainText("1.5 kg");

  await page.getByRole("button", { name: "Edit Flour" }).click();
  await expect(home).toHaveValue("1.5 kg");
  await expect(size).toHaveValue("1 kg");
  await home.fill("200");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(flour).toContainText("200 g");

  await page.getByLabel("New shopping item").fill("Flour");
  await page.getByLabel("New shopping item").press("Enter");
  const item = page.getByRole("checkbox", { name: "Flour" });
  await item.click();
  await expect(flour).toContainText("1.2 kg");
  await item.click(); // a mistake
  await expect(flour).toContainText("200 g");
  await flour.getByRole("radio", { name: "Out" }).click();
  await expect(flour).not.toContainText("200 g");
});

test("two numbers about a package give the third", async ({ page, request }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: /product$/ });
  const [size, pieces, weight] = [form.getByLabel("Package size"), form.getByLabel("Pieces in a package"), form.getByLabel("Grams per piece")];
  await form.getByLabel("Product name").fill("Patties");
  await form.getByLabel("Quantity at home").fill("200 g");
  await size.fill("400 g");
  await pieces.fill("4");
  await expect(weight).toHaveValue("100");
  await size.fill("500 g");
  await expect(weight).toHaveValue("125");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const patties = page.getByRole("group", { name: "Patties" });
  await expect(patties).toContainText("200 g · 1.6 pcs");

  await page.getByRole("button", { name: "Edit Patties" }).click();
  await expect(pieces).toHaveValue("4");
  await form.getByRole("radio", { name: "Pieces" }).click(); // from now on, they are counted
  await expect(form.getByLabel("Quantity at home")).toHaveValue("1.6 pcs");
  await weight.fill("100");
  await expect(size).toHaveValue("400 g");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const [saved] = await (await request.get("/api/fridge/products")).json();
  expect(saved).toMatchObject({ default_unit: "pcs", quantity: 1.6, package_quantity: 4, pieces_per_package: 4, grams_per_piece: 100 });
});

test("something new from the shopping list lands in the fridge", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByLabel("New shopping item").fill("Miso paste");
  await page.getByLabel("New shopping item").press("Enter");
  await page.getByRole("checkbox", { name: "Miso paste" }).click();
  const miso = page.getByRole("group", { name: "Miso paste" });
  await expect(miso).toContainText("Add nutrition");

  // The hint stays until someone enters the nutrition, even if it is 0.
  const form = page.getByRole("dialog", { name: "Edit product" });
  await page.getByRole("button", { name: "Edit Miso paste" }).click();
  await form.getByRole("radio", { name: "Produce" }).click();
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  await expect(miso).toContainText("Add nutrition");
  await page.getByRole("button", { name: "Edit Miso paste" }).click();
  await form.getByLabel("Kcal").fill("0");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(miso).toContainText("0 kcal");
});

test("adding or scanning something again makes no second entry", async ({ page, request }) => {
  await request.post("/api/fridge/products", {
    data: { name: "Lemon", category: "produce", stock_status: "out", default_unit: "g", kcal_100g: 20, protein_100g: 1, fat_100g: 0, carbs_100g: 9 },
  });
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: /product$/ });
  await form.getByLabel("Product name").fill("lemon ");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toHaveText("Lemon was already there and is up to date now");
  const lemon = page.getByRole("group", { name: "Lemon" });
  await expect(lemon).toHaveCount(1);
  await expect(lemon).toContainText("20 kcal"); // only the name was typed
  await expect(lemon.getByRole("radio", { name: "Have" })).toBeChecked();

  const changes: unknown[] = [];
  page.on("request", (sent) => {
    if (sent.method() === "PUT") changes.push(sent.postDataJSON().scanned);
  });
  for (const seen of ["Miso paste", "Already in the fridge: Miso paste"]) {
    const chooser = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: "Scan product" }).click();
    await (await chooser).setFiles("e2e/barcode.png");
    await expect(seen === "Miso paste" ? form.getByLabel("Product name") : page.getByRole("alert")).toBeVisible();
    if (seen !== "Miso paste") await expect(page.getByRole("alert")).toHaveText(seen);
    await form.getByRole("button", { name: "Save product" }).click();
    await expect(form).toBeHidden();
  }
  await expect(page.getByRole("group", { name: "Miso paste" })).toHaveCount(1);

  await page.getByRole("button", { name: "Edit Miso paste" }).click();
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  expect(changes).toEqual([true, false]); // only what was scanned replaces what the shopping list has just counted
});

test("scans a barcode photo and estimates loose food", async ({ page }) => {
  await page.goto("/#fridge");
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Scan product" }).click();
  await (await chooser).setFiles("e2e/barcode.png");
  const form = page.getByRole("dialog");
  await expect(form.getByLabel("Product name")).toHaveValue("Miso paste");
  await expect(form.getByLabel("Barcode", { exact: true })).toHaveValue("4012345678901");
  await expect(form.getByText("Open Food Facts · 85% sure")).toBeVisible();
  await form.getByRole("button", { name: "Save product" }).click();
  const miso = page.getByRole("group", { name: "Miso paste" });
  await expect(miso).toContainText("198 kcal");
  await expect(miso).toContainText("Open Food Facts · 85% sure");

  // The source belongs to the numbers: another name keeps it, other numbers are the person's own.
  await page.getByRole("button", { name: "Edit Miso paste" }).click();
  await form.getByLabel("Kcal").fill("200");
  await expect(form.getByText("Typed in · 100% sure")).toBeVisible();
  await form.getByLabel("Kcal").fill("198,0"); // the same number
  await expect(form.getByText("Open Food Facts · 85% sure")).toBeVisible();
  await form.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("button", { name: "Add product" }).click();
  await form.getByLabel("Product name").fill("Lemon");
  await form.getByRole("button", { name: "Estimate nutrition" }).click();
  await expect(form.getByLabel("Grams per piece")).toHaveValue("85");
  const picture = page.waitForEvent("filechooser");
  await form.getByRole("button", { name: "Take a picture" }).click();
  await (await picture).setFiles("e2e/barcode.png");
  await expect(form.getByLabel("Product picture")).toBeVisible();
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("group", { name: "Lemon" })).toContainText("29 kcal");
  await expect(page.getByRole("group", { name: "Lemon" })).toContainText("Estimated by Gemini · 80% sure");
});

test("asks how many pieces are in a scanned package", async ({ page }) => {
  // What the server says about buns when the package shows only the weight.
  const draft = { name: "Burger Buns", category: "bakery", stock_status: "have", default_unit: "g", kcal_100g: 280, protein_100g: 9, fat_100g: 5, carbs_100g: 48 };
  await page.route("**/api/fridge/scan", (route) =>
    route.fulfill({ json: { draft: { ...draft, quantity: 300, package_quantity: 300 }, source: "label", confidence: 95, ask_pieces: true } }),
  );
  await page.goto("/#fridge");
  const chooser = page.waitForEvent("filechooser");
  await page.getByRole("button", { name: "Scan product" }).click();
  await (await chooser).setFiles("e2e/barcode.png");
  const form = page.getByRole("dialog");
  await expect(form.getByText("How many are in it?")).toBeVisible();
  await form.getByLabel("Pieces in a package").fill("6");
  await expect(form.getByText("How many are in it?")).toBeHidden();
  await expect(form.getByLabel("Grams per piece")).toHaveValue("50");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("group", { name: "Burger Buns" })).toContainText("300 g · 6 pcs");
});

test("keeps the next shopping item that somebody types while the last one is being saved", async ({ page }) => {
  let save = () => {};
  const saving = new Promise<void>((resolve) => (save = resolve));
  await page.route("**/api/shopping", async (route) => {
    if (route.request().method() === "POST") await saving;
    await route.continue();
  });
  await page.goto("/#fridge");
  const field = page.getByRole("textbox", { name: "New shopping item" });
  await field.fill("Milk");
  await field.press("Enter");
  await field.fill("Eggs");
  save();
  await expect(page.getByRole("checkbox", { name: "Milk" })).toBeVisible();
  await expect(field).toHaveValue("Eggs");
  await field.press("Enter");
  await expect(page.getByRole("checkbox", { name: "Eggs" })).toBeVisible();
  await expect(field).toHaveValue("");
});
