const http = require("node:http");
const { getDefaultConfig } = require("expo/metro-config");

const config = getDefaultConfig(__dirname);

// In development, send /api requests to the Go server so the app sees one origin, as in production.
config.server.enhanceMiddleware = (metro) => (req, res, next) => {
  if (!req.url.startsWith("/api/")) return metro(req, res, next);
  const upstream = http.request(
    { host: "127.0.0.1", port: 8080, path: req.url, method: req.method, headers: req.headers },
    (reply) => {
      res.writeHead(reply.statusCode, reply.headers);
      reply.pipe(res);
    },
  );
  upstream.on("error", () => {
    if (!res.headersSent) res.writeHead(502);
    res.end();
  });
  res.on("close", () => upstream.destroy());
  req.pipe(upstream);
};

module.exports = config;
