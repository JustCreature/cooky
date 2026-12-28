import { defineConfig } from "@playwright/test";

// Halves of the suite (--shard) can run side by side when each gets its own port.
const port = Number(process.env.E2E_PORT ?? 18090);
const url = `http://127.0.0.1:${port}`;
const fakes = `http://127.0.0.1:${port + 9}`;
const zone = "Europe/Berlin"; // browser and server must agree on what "today" is
process.env.TZ = zone; // and so must the tests, because CI runs in UTC

// One real Chrome, one worker: all tests share one server and one database.
export default defineConfig({
  testDir: "./e2e",
  outputDir: `./test-results/${port}`,
  workers: 1,
  timeout: 20_000,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [["github"], ["html", { open: "never", outputFolder: `playwright-report/${port}` }]] : "list",
  use: {
    baseURL: url,
    channel: "chrome",
    viewport: { width: 1024, height: 768 },
    timezoneId: zone,
    trace: "retain-on-failure",
    permissions: ["microphone"],
    launchOptions: { args: ["--use-fake-device-for-media-stream"] },
  },
  webServer: [
    { command: "node e2e/fakes.mjs", url: `${fakes}/health`, env: { PORT: String(port + 9) } },
    {
      command: "./scripts/e2e-server.sh",
      cwd: "..",
      url: `${url}/api/health`,
      env: {
        ADDR: `127.0.0.1:${port}`,
        TIMEZONE: zone,
        WEATHER_URL: fakes,
        PHOTOS_URL: fakes,
        FOOD_FACTS_URL: fakes,
        YOUTUBE_URL: fakes,
        YOUTUBE_IMAGE_URL: fakes,
        YT_DLP: "./web/e2e/yt-dlp.sh",
        SPOTIFY_ACCOUNTS_URL: fakes,
        SPOTIFY_URL: fakes,
        SPOTIFY_CLIENT_ID: "test",
        PUBLIC_URL: url,
        GEMINI_URL: fakes,
        NOTE_PAUSE: "0s",
        GEMINI_API_KEY: "test",
      },
      gracefulShutdown: { signal: "SIGTERM", timeout: 5000 },
    },
  ],
});
