// Stands in for third-party services so that UI tests never use the internet.
import { Buffer } from "node:buffer";
import { createServer } from "node:http";

const pixel = Buffer.from("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==", "base64");

const recipe = {
  title: "Tofu Ramen",
  servings: 2,
  est_total_sec: 1200,
  ingredients: [{ name: "Tofu", amount: 200, unit: "g", store_category: "protein" }],
  steps: [{ title: "Simmer broth", text: "Simmer gently.", est_timer_sec: 300 }],
};

const estimate = {
  found: true,
  name: "Lemon",
  barcode: "",
  category: "produce",
  default_unit: "pcs",
  kcal_100g: 29,
  protein_100g: 1.1,
  fat_100g: 0.3,
  carbs_100g: 9.3,
  grams_per_piece: 85,
};

/** Picks the answer that fits the requested JSON schema. */
function structured(schema) {
  if (schema.properties.found) return estimate;
  return recipe;
}

/** Returns structured data when JSON is requested, and otherwise repeats the last question. */
async function answerAsGemini(req, res) {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw);
  const question = body.contents.at(-1).parts[0].text;
  const text = body.generationConfig?.responseMimeType ? JSON.stringify(structured(body.generationConfig.responseJsonSchema)) : `You asked: ${question}`;
  res.setHeader("Content-Type", "application/json");
  res.end(JSON.stringify({ candidates: [{ content: { role: "model", parts: [{ text }] } }] }));
}

createServer((req, res) => {
  const { pathname } = new URL(req.url, "http://fake");
  if (pathname === "/health") {
    res.end("ok");
  } else if (pathname === "/v1/forecast") {
    res.end(JSON.stringify({ current: { temperature_2m: 7.6, weather_code: 3 } }));
  } else if (pathname.startsWith("/seed/")) {
    res.setHeader("Content-Type", "image/webp");
    res.end(pixel);
  } else if (pathname === "/oembed") {
    res.end(JSON.stringify({ title: "Miso Ramen", author_name: "J-Kitchen" }));
  } else if (pathname === "/api/v2/product/4012345678901.json") {
    const nutriments = { "energy-kcal_100g": 198, proteins_100g: 12, fat_100g: 6, carbohydrates_100g: 26 };
    res.end(JSON.stringify({ status: 1, product: { product_name: "Miso paste", nutriments } }));
  } else if (pathname.startsWith("/v1/models/")) {
    answerAsGemini(req, res);
  } else {
    res.statusCode = 404;
    res.end();
  }
}).listen(18099, "127.0.0.1");
