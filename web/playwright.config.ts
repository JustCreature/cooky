import { defineConfig } from "@playwright/test";

const url = "http://127.0.0.1:18090";
const fakes = "http://127.0.0.1:18099";
const zone = "Europe/Berlin"; // browser and server must agree on what "today" is

// One real Chrome, one worker: all tests share one server and one database.
export default defineConfig({
  testDir: "./e2e",
  workers: 1,
  timeout: 20_000,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [["github"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: url,
    channel: "chrome",
    viewport: { width: 1024, height: 768 },
    timezoneId: zone,
    trace: "retain-on-failure",
  },
  webServer: [
    { command: "node e2e/fakes.mjs", url: `${fakes}/health` },
    {
      command: "./scripts/e2e-server.sh",
      cwd: "..",
      url: `${url}/api/health`,
      env: {
        ADDR: "127.0.0.1:18090",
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
        GEMINI_API_KEY: "test",
      },
      gracefulShutdown: { signal: "SIGTERM", timeout: 5000 },
    },
  ],
});
