import type { APIRequestContext } from "@playwright/test";

const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10);

/** Deletes everything the tests can create, because all of them share one database. */
export async function emptyKitchen(request: APIRequestContext) {
  await request.post("/api/cooking/finish", { data: { outcome: "abandoned" } });
  for (const path of ["/api/recipes", "/api/fridge/products", "/api/shopping", "/api/media", "/api/memories", "/api/stores"]) {
    const items = (await (await request.get(path)).json()) as { id: number }[];
    await Promise.all(items.map(({ id }) => request.delete(`${path}/${id}`)));
  }
  const totals = await request.get(`/api/macros/totals?from=${day(-200)}&to=${day(1)}`);
  for (const date of new Set(((await totals.json()) as { date: string }[]).map((day) => day.date))) {
    const entries = (await (await request.get(`/api/macros/diary?date=${date}`)).json()) as { id: number }[];
    await Promise.all(entries.map(({ id }) => request.delete(`/api/macros/diary/${id}`)));
  }
}
