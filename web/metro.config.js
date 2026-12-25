const http = require("node:http");
const { getDefaultConfig } = require("expo/metro-config");

const config = getDefaultConfig(__dirname);

// ADDR is where the server listens, see .env.example. Without a host, or with 0.0.0.0, that is every interface.
const addr = process.env.ADDR || "127.0.0.1:8080";
const server = `http://${addr.replace(/^(0\.0\.0\.0|\[::\])?:/, "127.0.0.1:")}`;

// In development, send /api requests to the Go server so the app sees one origin, as in production.
config.server.enhanceMiddleware = (metro) => (req, res, next) => {
  if (!req.url.startsWith("/api/")) return metro(req, res, next);
  const upstream = http.request(server + req.url, { method: req.method, headers: req.headers }, (reply) => {
    res.writeHead(reply.statusCode, reply.headers);
    reply.pipe(res);
  });
  upstream.on("error", () => {
    if (!res.headersSent) res.writeHead(502);
    res.end();
  });
  res.on("close", () => upstream.destroy());
  req.pipe(upstream);
};

module.exports = config;
