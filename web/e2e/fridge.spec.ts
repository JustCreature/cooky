import { expect, type Page, test } from "@playwright/test";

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
  await page.getByRole("button", { name: "Show every quantity" }).click();
  await expect(quantity.getByRole("checkbox", { name: "Out" })).not.toBeChecked();
  await expect(page.getByRole("button", { name: "Show every quantity" })).toBeDisabled(); // nothing left to clear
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
  await expect(home).toHaveValue("1500");
  await expect(size).toHaveValue("1000");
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
  await expect(form.getByLabel("Quantity at home")).toHaveValue("1.6");
  await weight.fill("100");
  await expect(size).toHaveValue("400");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const [saved] = await (await request.get("/api/fridge/products")).json();
  expect(saved).toMatchObject({ default_unit: "pcs", quantity: 1.6, package_quantity: 4, pieces_per_package: 4, grams_per_piece: 100 });
});

test("what is at home can be packages, and the rest is calculated", async ({ page, request }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: /product$/ });
  const [home, size] = [form.getByLabel("Quantity at home"), form.getByLabel("Package size")];
  const packages = form.getByRole("radio", { name: "Packages" });
  await form.getByLabel("Product name").fill("Fries");
  await expect(packages).toBeHidden(); // nobody knows yet what one holds
  await size.fill("0,75 kg");
  await home.fill("375");
  await expect(size).toHaveValue("750"); // after leaving the field
  await expect(form.getByText("= 0.5 packages")).toBeVisible();
  await packages.click();
  await expect(home).toHaveValue("0.5");
  await home.fill("2");
  await expect(form.getByText("= 1.5 kg")).toBeVisible();
  await size.fill("");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("alert")).toHaveText("How much is in one package?");
  await size.fill("750");
  await form.getByLabel("Pieces in a package").fill("150");
  await expect(form.getByText("= 1.5 kg · 300 pcs")).toBeVisible();
  await form.getByRole("radio", { name: "g", exact: true }).click();
  await expect(home).toHaveValue("1500");
  await packages.click();
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const [saved] = await (await request.get("/api/fridge/products")).json();
  expect(saved).toMatchObject({ default_unit: "g", quantity: 1500, package_quantity: 750, pieces_per_package: 150, grams_per_piece: 5 });
  await page.getByRole("button", { name: "Edit Fries" }).click();
  await expect(packages).toBeChecked();
  await form.getByRole("radio", { name: "g", exact: true }).click();
  await home.fill("550");
  await packages.click();
  await expect(home).toHaveValue("0.73");
  await expect(form.getByText("= 550 g · 110 pcs")).toBeVisible(); // rounding changes nothing that is there
  await home.click();
  await expect.poll(() => home.evaluate((field: HTMLInputElement) => field.selectionEnd! - field.selectionStart!)).toBe("0.73".length);
  await page.keyboard.type("2"); // instead of the old number, and not behind it
  await expect(home).toHaveValue("2");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(page.getByRole("group", { name: "Fries" })).toContainText("2 packages · 1.5 kg");
  await page.reload(); // everybody counts it in packages from now on
  await page.getByRole("button", { name: "Edit Fries" }).click();
  await expect(packages).toBeChecked();
  await expect(home).toHaveValue("2");
  await form.getByRole("radio", { name: "Pieces" }).click();
  await expect(home).toHaveValue("300");
  await form.getByRole("button", { name: "Save product" }).click();
  await page.getByRole("button", { name: "Edit Fries" }).click();
  await expect(form.getByRole("radio", { name: "Pieces" })).toBeChecked();
});

test("packages of an unknown size never become grams", async ({ page }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  const [home, size] = [form.getByLabel("Quantity at home"), form.getByLabel("Package size")];
  await size.fill("750");
  await form.getByRole("radio", { name: "Packages" }).click();
  await home.fill("2");
  await size.fill("");
  await form.getByRole("radio", { name: "g", exact: true }).click();
  await expect(home).toHaveValue(""); // and not 2 g
});

test("an estimate in another unit keeps what is at home", async ({ page, request }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  await form.getByLabel("Product name").fill("Lemon");
  await form.getByLabel("Package size").fill("850");
  await form.getByLabel("Quantity at home").fill("550");
  await form.getByRole("radio", { name: "Packages" }).click();
  await expect(form.getByLabel("Quantity at home")).toHaveValue("0.65"); // rounded, and still 550 g
  await form.getByRole("button", { name: "Estimate nutrition" }).click(); // lemons are counted, and one has 85 g
  await expect(form.getByLabel("Grams per piece")).toHaveValue("85");
  await expect(form.getByText("= 549.95 g · 6.47 pcs")).toBeVisible(); // and not 6.5
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const [saved] = await (await request.get("/api/fridge/products")).json();
  expect(saved).toMatchObject({ default_unit: "pcs", quantity: 6.47, package_quantity: 10, grams_per_piece: 85 });
});

test("a second picture does not replace the first one", async ({ page, request }) => {
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  await form.getByLabel("Product name").fill("Rice cakes");
  for (const [at, name] of ["Add a picture", "Another picture"].entries()) {
    const chooser = page.waitForEvent("filechooser");
    await form.getByRole("button", { name }).click();
    const uploaded = page.waitForResponse("**/api/uploads");
    await (await chooser).setFiles({ name: "photo.png", mimeType: "image/png", buffer: Buffer.from(await drawing(page, 11 + at), "base64") });
    await uploaded;
  }
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const [saved] = await (await request.get("/api/fridge/products")).json();
  expect(saved.photo_count).toBe(2);
});

test("the form of a product fits on the screen of the iPad", async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 690 }); // with the bars of Safari
  await page.goto("/#fridge");
  await page.getByRole("button", { name: "Add product" }).click();
  const form = page.getByRole("dialog", { name: "New product" });
  await expect(form.getByRole("button", { name: "Save product" })).toBeInViewport({ ratio: 1 });
  const top = async (name: string) => (await form.getByRole("radio", { name, exact: true }).boundingBox())!.y;
  expect(await top("Produce")).toBe(await top("Other")); // one line for the types
  expect(await top("g")).toBe(await top("Pieces"));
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
  await form.getByRole("button", { name: "Add a picture" }).click();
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

/** A picture that looks like no other one. */
const drawing = (page: Page, seed: number) =>
  page.evaluate((seed) => {
    const canvas = document.createElement("canvas");
    [canvas.width, canvas.height] = [1200, 900];
    const pen = canvas.getContext("2d")!;
    for (let i = 0; i < 48; i++) {
      pen.fillStyle = `hsl(${seed * 90}, 60%, ${(((i + 1) * (seed + 3) * 37) % 90) + 5}%)`;
      pen.fillRect((i % 8) * 150, Math.floor(i / 8) * 150, 150, 150);
    }
    return canvas.toDataURL("image/jpeg").split(",")[1] ?? "";
  }, seed);

test("opens the photos of a product that has no picture", async ({ page, request }) => {
  const data = { name: "Carrots", category: "produce", stock_status: "have", default_unit: "g", kcal_100g: 45, protein_100g: 1, fat_100g: 0, carbs_100g: 10 };
  const { id } = (await (await request.post("/api/fridge/products", { data })).json()) as { id: number };
  await page.route("**/api/fridge/products", async (route) => {
    const products = (await (await route.fetch()).json()) as object[];
    await route.fulfill({ json: products.map((product) => ({ ...product, image: undefined })) }); // its only photo shows other products as well
  });
  await page.goto("/#fridge");
  await request.post(`/api/fridge/products/${id}/photos`, { data: { photo: await drawing(page, 4) } });
  await expect(page.getByRole("button", { name: "Photos of Carrots" })).toBeVisible();
  await page.getByRole("button", { name: "Edit Carrots" }).click();
  await page.getByRole("button", { name: "All photos" }).click();
  await expect(page.getByRole("dialog", { name: "Photos of Carrots" }).getByRole("status")).toHaveText("1 of 1");
});

test("looks at all photos of a product, and chooses the main one", async ({ page, request }) => {
  const created = await request.post("/api/fridge/products", {
    data: { name: "Crackers", category: "bakery", stock_status: "have", default_unit: "g", kcal_100g: 450, protein_100g: 7, fat_100g: 18, carbs_100g: 64 },
  });
  const { id } = (await created.json()) as { id: number };
  await page.route("**/api/fridge/products", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    const answer = await route.fetch();
    const products = (await answer.json()) as object[];
    await route.fulfill({ json: products.map((product) => ({ ...product, additional_info: "Kekse" })) }); // written by Gemini, and nothing for the form
  });
  await page.goto("/#fridge");
  for (const seed of [1, 2, 3]) {
    const photo = await drawing(page, seed);
    expect((await request.post(`/api/fridge/products/${id}/photos`, { data: { photo } })).status()).toBe(201);
  }
  const open = page.getByRole("button", { name: "Photos of Crackers" });
  const picture = open.locator("img");
  await expect(open).toBeVisible();
  const before = await picture.getAttribute("src");

  await open.click();
  const viewer = page.getByRole("dialog", { name: "Photos of Crackers" });
  await expect(viewer.getByRole("status")).toHaveText("1 of 3");
  await expect(viewer.getByText("★ Main picture")).toBeVisible();
  await expect(viewer.locator("img[src*=large]")).toHaveCount(1); // the others would need too much memory
  await expect(viewer.getByRole("button", { name: "Previous photo" })).toBeHidden();
  await viewer.getByRole("button", { name: "Next photo" }).click();
  await expect(viewer.getByRole("status")).toHaveText("2 of 3");

  const photo = viewer.getByAltText("Photo", { exact: true });
  await photo.click({ position: { x: 700, y: 100 } });
  const larger = viewer.getByAltText("Photo, larger");
  await expect(larger).toBeVisible();
  expect(await larger.evaluate((img) => img.parentElement!.scrollLeft)).toBeGreaterThan(300); // where the tap was
  await larger.click();
  await expect(photo).toBeVisible();

  await viewer.getByRole("button", { name: "Use as main picture" }).click();
  await expect(viewer.getByText("★ Main picture")).toBeVisible();
  await expect(viewer.getByRole("status")).toHaveText("2 of 3");
  page.once("dialog", (dialog) => void dialog.accept());
  await viewer.getByRole("button", { name: "Photo 1" }).click();
  await viewer.getByRole("button", { name: "Delete photo" }).click();
  await expect(viewer.getByRole("status")).toHaveText("1 of 2");
  const chooser = page.waitForEvent("filechooser");
  await viewer.getByRole("button", { name: "Add a photo" }).click();
  await (await chooser).setFiles("e2e/barcode.png");
  await expect(viewer.getByRole("status")).toHaveText("3 of 3");
  await viewer.getByRole("button", { name: "Close photos" }).click();
  await expect(viewer).toBeHidden();
  expect(await picture.getAttribute("src")).not.toBe(before);

  // From the form as well, which keeps what somebody has typed, and does not bring the old picture back.
  await page.getByRole("button", { name: "Edit Crackers" }).click();
  const form = page.getByRole("dialog", { name: "Edit product" });
  await form.getByLabel("Product name").fill("Salty crackers");
  await form.getByRole("button", { name: "All photos" }).click();
  await viewer.getByRole("button", { name: "Next photo" }).click();
  await viewer.getByRole("button", { name: "Use as main picture" }).click();
  await expect(viewer.getByText("★ Main picture")).toBeVisible();
  await viewer.getByRole("button", { name: "Close photos" }).click();
  await expect(form.getByLabel("Product name")).toHaveValue("Salty crackers");
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  const photos = (await (await request.get(`/api/fridge/products/${id}/photos`)).json()) as { is_main: boolean }[];
  expect(photos.map(({ is_main }) => is_main)).toEqual([false, true, false]);
});

test("the page comes back when the keyboard of an iPad has moved it", async ({ page }) => {
  await page.goto("/#fridge");
  const search = page.getByRole("textbox", { name: /search/i });
  await search.click();
  // What Safari does for a keyboard, and does not take back.
  await page.evaluate(() => {
    document.documentElement.style.height = "150%";
    document.body.style.overflow = "visible";
    window.scrollTo(0, 90);
  });
  expect(await page.evaluate(() => window.scrollY)).toBe(90); // nobody moves it while somebody is typing
  await search.blur();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0);
});

test("a tap next to the form does not throw away what somebody has typed", async ({ page, request }) => {
  await request.post("/api/fridge/products", { data: { category: "pantry", stock_status: "have", name: "Honey sauce", default_unit: "ml", quantity: 280, package_quantity: 300, in_packages: true, kcal_100g: 100, protein_100g: 1, fat_100g: 1, carbs_100g: 1 } });
  await page.goto("/#fridge");
  const form = page.getByRole("dialog", { name: "Edit product" });
  const edit = page.getByRole("button", { name: "Edit Honey sauce" });
  const nextToIt = () => page.mouse.click(12, 400);
  await edit.click();
  await nextToIt(); // nothing would be lost
  await expect(form).toBeHidden();
  await edit.click();
  const home = form.getByLabel("Quantity at home");
  await expect(home).toHaveValue("0.93");
  await home.fill("1");
  await nextToIt();
  await expect(page.getByRole("alert")).toContainText("not saved yet");
  await expect(home).toHaveValue("1");
  // Safari looks for "fixed" things in another place than where it draws them, after the keyboard was there.
  expect(await page.evaluate(() => [...document.querySelectorAll("body *")].filter((node) => getComputedStyle(node).position === "fixed").length)).toBe(0);
  const covers = await page.evaluate(() => { const { x, y, width, height } = document.querySelector("[aria-modal]")!.getBoundingClientRect(); return [x, y, width, height]; });
  expect(covers).toEqual([0, 0, page.viewportSize()!.width, page.viewportSize()!.height]);
  await form.getByRole("button", { name: "Save product" }).click();
  await expect(form).toBeHidden();
  await expect(page.getByRole("group", { name: "Honey sauce" })).toContainText("1 package · 300 ml");
  await edit.click();
  await home.fill("2");
  await form.getByRole("button", { name: "Close" }).click(); // on purpose
  // The same for what nobody has typed.
  await edit.click();
  await form.getByRole("radio", { name: "Out" }).click();
  await nextToIt();
  await expect(form.getByRole("radio", { name: "Out" })).toBeChecked();
  await form.getByRole("radio", { name: "Have" }).click(); // as before
  await nextToIt();
  await expect(form).toBeHidden();
  await expect(page.getByRole("group", { name: "Honey sauce" })).toContainText("1 package · 300 ml");
});
