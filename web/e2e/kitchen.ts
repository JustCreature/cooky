import { type APIRequestContext, expect, type Page } from "@playwright/test";

const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10);

/** Deletes everything the tests can create, because all of them share one database. */
export async function emptyKitchen(request: APIRequestContext) {
  await request.post("/api/cooking/finish", { data: { outcome: "abandoned" } });
  const { timers } = (await (await request.get("/api/timers")).json()) as { timers: { id: number }[] };
  await Promise.all(timers.map(({ id }) => request.delete(`/api/timers/${id}`)));
  const recipes = (await (await request.get("/api/recipes")).json()) as { id: number; is_locked: boolean }[];
  await Promise.all(recipes.filter(({ is_locked }) => is_locked).map(({ id }) => request.put(`/api/recipes/${id}/lock`, { data: { locked: false } })));
  for (const path of ["/api/improvisations", "/api/recipes", "/api/fridge/products", "/api/shopping", "/api/media", "/api/memories", "/api/stores"]) {
    const items = (await (await request.get(path)).json()) as { id: number }[];
    await Promise.all(items.map(({ id }) => request.delete(`${path}/${id}`)));
  }
  await request.put("/api/settings", { data: { language: "en" } });
  for (const person of ["person1", "person2"]) {
    await request.put(`/api/household/${person}/name`, { data: { name: "" } });
    await request.put(`/api/household/${person}/goals`, { data: { by: "calories", kcal: 2000 } });
  }
  const totals = await request.get(`/api/macros/totals?from=${day(-200)}&to=${day(1)}`);
  for (const date of new Set(((await totals.json()) as { date: string }[]).map((day) => day.date))) {
    const entries = (await (await request.get(`/api/macros/diary?date=${date}`)).json()) as { id: number }[];
    await Promise.all(entries.map(({ id }) => request.delete(`/api/macros/diary/${id}`)));
  }
}

type Amount = [name: string, amount: number, unit: string];

export async function addRecipe(request: APIRequestContext, title: string, needs: Amount[] = [["Ramen noodles", 200, "g"]]): Promise<number> {
  const response = await request.post("/api/recipes", {
    data: {
      title,
      servings: 2,
      est_total_sec: 1500,
      steps: [
        { title: "Prep aromatics", text: "Mince garlic and ginger.", est_timer_sec: 0 },
        { title: "Simmer broth", text: "Add stock and whisk in miso.", est_timer_sec: 180 },
      ],
      ingredients: needs.map(([name, amount, unit]) => ({ name, amount, unit, store_category: "pantry" })),
    },
  });
  expect(response.status()).toBe(201);
  return ((await response.json()) as { id: number }).id;
}

/** Chooses something behind the three dots of an open recipe. */
export async function choose(page: Page, name: string) {
  await page.getByRole("button", { name: "More", exact: true }).click();
  await page.getByRole("menuitem", { name, exact: true }).click();
}

/** With a tap next to it. The Escape key only works some milliseconds after a menu has opened, and a test is faster than that. */
export async function closeMenu(page: Page) {
  await page.getByLabel("Close menu").click({ position: { x: 5, y: 5 } });
  await expect(page.getByRole("menu")).toBeHidden();
}

export async function filterRecipes(page: Page, name: string) {
  await page.getByRole("button", { name: "Filter recipes" }).click();
  await page.getByRole("radio", { name }).click();
}

/** Counts the beeps of the page. */
export async function countBeeps(page: Page) {
  await page.addInitScript(() => {
    const { start } = OscillatorNode.prototype;
    const counter = Object.assign(window, { beeps: 0 });
    OscillatorNode.prototype.start = function (...args) {
      counter.beeps++;
      return start.apply(this, args);
    };
  });
  return () => page.evaluate(() => (window as unknown as { beeps: number }).beeps);
}
