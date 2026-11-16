import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests",
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  use: {
    baseURL: "http://127.0.0.1:3006",
    viewport: { width: 1440, height: 1000 },
    trace: "retain-on-failure",
    ...(process.env.PLAYWRIGHT_CHANNEL ? { channel: process.env.PLAYWRIGHT_CHANNEL } : {}),
  },
  webServer: {
    command: "npm run dev -- --hostname 127.0.0.1 --port 3006",
    url: "http://127.0.0.1:3006",
    reuseExistingServer: false,
    env: { NEXT_PUBLIC_MONASHMATE_DEMO: "true", BACKEND_URL: "http://127.0.0.1:1" },
    timeout: 120_000,
  },
});
