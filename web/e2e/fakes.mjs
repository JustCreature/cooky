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
  basis: "estimate",
  confidence: 80,
};

/** Finds products of the fridge in notes like "I add 200 g of tofu". Whatever else is in a note stays unnoticed. */
function noted({ fridge, new_notes }) {
  const ingredients = new_notes.flatMap((note) =>
    fridge
      .filter(({ name }) => note.toLowerCase().includes(name.toLowerCase()))
      .map(({ id, name }) => {
        const said = /\d+/.exec(note)?.[0] ?? "";
        return { id: 0, product_id: id, name, change: "add", said, amount: Number(said), unit: "g", share: 0, of: "rest", store_category: "other" };
      }),
  );
  return { ingredients, title: new_notes.join().includes("cream") ? "Creamy tofu" : "" };
}

const written = {
  title: "Creamy Tofu",
  servings: 2,
  est_total_sec: 900,
  steps: [{ title: "Fry the tofu", text: "Fry 200 g of tofu.", est_timer_sec: 600 }],
};

/** Picks the answer that fits the requested JSON schema. */
function structured(schema, question) {
  if (Object.keys(schema.properties).sort().join() === "ingredients,title") return noted(JSON.parse(question));
  if (schema.properties.steps && !schema.properties.ingredients) return written;
  if (schema.properties.heard) return { heard: "It is too salty", kind: "answer", text: "Add some water.", minutes: 0, language: "en" };
  if (schema.properties.goods) return { name: "Dairy", goods: "milk, cheese", found: true };
  if (schema.properties.found) return question === "What is this product?" ? { ...estimate, found: false } : estimate; // nothing can be read on the photos
  if (schema.properties.story) return { story: "Remember the goose?" };
  if (schema.properties.writing) return { text: "A menu at the sea", writing: "Fish 12", date: "" };
  if (Object.keys(schema.properties).join() === "text") return { text: "The colors are hard to read." };
  return recipe;
}

/** Finds the aisle whose sign names an item. The question ends with the item, like "Milk (dairy)". */
function decide({ questions }) {
  const answers = Object.entries(questions).map(([id, { instructions, criteria }]) => {
    const item = instructions.split(": ").at(-1).split(" (")[0].toLowerCase();
    const choice = Object.keys(criteria).find((option) => option.startsWith("aisle") && criteria[option].includes(item)) ?? "none";
    return [id, { type: "choice", choice, confidence: 0.9, probabilities: { [choice]: 0.9 } }];
  });
  return { answers: Object.fromEntries(answers) };
}

/** Returns structured data when JSON is requested, and otherwise repeats the last question. */
async function answerAsGemini(req, res) {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw);
  res.setHeader("Content-Type", "application/json");
  if (body.questions) return res.end(JSON.stringify(decide(body)));
  const question = body.contents.at(-1).parts[0].text;
  const text = body.generationConfig?.responseMimeType ? JSON.stringify(structured(body.generationConfig.responseJsonSchema, question)) : question ? `You asked: ${question}` : "The colors are hard to read."; // a recording has no text
  res.end(JSON.stringify({ candidates: [{ content: { role: "model", parts: [{ text }] } }] }));
}

const songs = ["Feeling Good", "Sinnerman"];
const player = { playing: false, song: 0, volume: 40, speaker: "tv" };
const speakers = () =>
  [["tv", "Living Room TV"], ["ipad", "iPad"]].map(([id, name]) => ({
    id, name, type: "TV", is_active: id === player.speaker, volume_percent: player.volume, supports_volume: true,
  }));

async function answerAsSpotify(req, res, { pathname, searchParams }) {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const command = `${req.method} ${pathname.replace("/v1/me/player", "")}`;
  if (command === "GET /devices") return res.end(JSON.stringify({ devices: speakers() }));
  if (command === "GET ") {
    const item = { name: songs[player.song], duration_ms: 200_000, artists: [{ name: "Nina Simone" }], album: { images: [] } };
    const device = speakers().find(({ is_active }) => is_active);
    return res.end(JSON.stringify({ is_playing: player.playing, progress_ms: 0, device, item }));
  }
  if (command === "PUT /play") player.playing = true;
  if (command === "PUT /pause") player.playing = false;
  if (command === "POST /next") player.song = 1;
  if (command === "PUT /volume") player.volume = Number(searchParams.get("volume_percent"));
  if (command === "PUT ") player.speaker = JSON.parse(raw).device_ids[0];
  res.statusCode = 204;
  res.end();
}

createServer((req, res) => {
  const url = new URL(req.url, "http://fake");
  const { pathname, searchParams } = url;
  if (pathname === "/health") {
    res.end("ok");
  } else if (pathname === "/v1/forecast") {
    res.end(JSON.stringify({ current: { temperature_2m: 7.6, weather_code: 3 } }));
  } else if (pathname.startsWith("/seed/")) {
    res.setHeader("Content-Type", "image/webp");
    res.end(Buffer.concat([pixel, Buffer.from(pathname)])); // every address has another picture, although they look the same
  } else if (pathname === "/authorize") {
    // Without show_dialog, Spotify takes the account that the browser used last.
    const link = (name) => `<a href="${searchParams.get("redirect_uri")}?code=${name}&state=${searchParams.get("state")}">Continue as ${name}</a>`;
    res.setHeader("Content-Type", "text/html");
    res.end(searchParams.get("show_dialog") === "true" ? `${link("Alex")} ${link("Sam")}` : "no choice");
  } else if (pathname === "/api/token") {
    let form = "";
    req.on("data", (chunk) => (form += chunk)).on("end", () => {
      const name = new URLSearchParams(form).get("code");
      res.end(JSON.stringify({ access_token: name, refresh_token: name, expires_in: 3600 }));
    });
  } else if (pathname === "/v1/me") {
    const name = req.headers.authorization.replace("Bearer ", "");
    res.end(JSON.stringify({ account_id: name, display_name: name }));
  } else if (pathname.startsWith("/v1/me/player")) {
    answerAsSpotify(req, res, url);
  } else if (pathname === "/oembed") {
    res.end(JSON.stringify({ title: "Miso Ramen", author_name: "J-Kitchen" }));
  } else if (pathname === "/api/v2/product/4012345678901.json") {
    const nutriments = { "energy-kcal_100g": 198, proteins_100g: 12, fat_100g: 6, carbohydrates_100g: 26 };
    res.end(JSON.stringify({ status: 1, product: { product_name: "Miso paste", nutriments } }));
  } else if (pathname.startsWith("/v1beta/")) {
    answerAsGemini(req, res);
  } else {
    res.statusCode = 404;
    res.end();
  }
}).listen(Number(process.env.PORT ?? 18099), "127.0.0.1");
