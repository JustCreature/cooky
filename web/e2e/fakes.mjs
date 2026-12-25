// Stands in for third-party services so that UI tests never use the internet.
import { Buffer } from "node:buffer";
import { createServer } from "node:http";

const pixel = Buffer.from("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==", "base64");

createServer((req, res) => {
  const { pathname } = new URL(req.url, "http://fake");
  if (pathname === "/health") {
    res.end("ok");
  } else if (pathname === "/v1/forecast") {
    res.end(JSON.stringify({ current: { temperature_2m: 7.6, weather_code: 3 } }));
  } else if (pathname.startsWith("/seed/")) {
    res.setHeader("Content-Type", "image/webp");
    res.end(pixel);
  } else {
    res.statusCode = 404;
    res.end();
  }
}).listen(18099, "127.0.0.1");
