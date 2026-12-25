import type { APIRequestContext } from "@playwright/test";

/** Deletes everything the tests can create, because all of them share one database. */
export async function emptyKitchen(request: APIRequestContext) {
  await request.post("/api/cooking/finish", { data: { outcome: "abandoned" } });
  for (const path of ["/api/recipes", "/api/fridge/products", "/api/shopping"]) {
    const items = (await (await request.get(path)).json()) as { id: number }[];
    await Promise.all(items.map(({ id }) => request.delete(`${path}/${id}`)));
  }
}
