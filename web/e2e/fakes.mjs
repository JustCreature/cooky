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

/** Returns a recipe when JSON is requested, and otherwise repeats the last question. */
async function answerAsGemini(req, res) {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw);
  const question = body.contents.at(-1).parts[0].text;
  const text = body.generationConfig?.responseMimeType ? JSON.stringify(recipe) : `You asked: ${question}`;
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
  } else if (pathname.startsWith("/v1/models/")) {
    answerAsGemini(req, res);
  } else {
    res.statusCode = 404;
    res.end();
  }
}).listen(18099, "127.0.0.1");
