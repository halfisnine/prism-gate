import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "./tests",
  workers: 1,
  timeout: 30000,
  reporter: "list",
  use: {
    trace: "retain-on-failure",
    viewport: { width: 1440, height: 1000 },
    launchOptions: {
      executablePath: process.env.PRISMGATE_BROWSER_PATH || undefined,
    },
  },
});
