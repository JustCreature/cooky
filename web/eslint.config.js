const { defineConfig, globalIgnores } = require("eslint/config");
const expo = require("eslint-config-expo/flat");

module.exports = defineConfig([
  globalIgnores(["src/api/schema.d.ts", ".expo/", "playwright-report/", "test-results/"]),
  expo,
  { files: ["*.config.js"], languageOptions: { globals: { __dirname: "readonly" } } },
]);
