import { defineConfig } from "@playwright/test";
const testPort = Number(process.env.PRISMGATE_TEST_PORT || 4178);
if (!Number.isInteger(testPort) || testPort < 1 || testPort > 65535)
  throw new Error("Invalid PRISMGATE_TEST_PORT");
export default defineConfig({
  testDir: "./tests",
  timeout: 30000,
  workers: 1,
  reporter: "list",
  webServer: process.env.CI
    ? {
        command: `npm run preview -- --port ${testPort}`,
        url: `http://127.0.0.1:${testPort}`,
        reuseExistingServer: false,
        timeout: 30000,
      }
    : undefined,
  use: {
    baseURL: `http://127.0.0.1:${testPort}`,
    viewport: { width: 1440, height: 1080 },
    launchOptions: {
      executablePath: process.env.PRISMGATE_BROWSER_PATH || undefined,
    },
  },
});
