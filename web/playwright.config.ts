import { defineConfig } from "@playwright/test";
const port = Number(process.env.PRISMGATE_UI_TEST_PORT || 4183);
if (!Number.isInteger(port) || port < 1 || port > 65535)
  throw new Error("Invalid test port");
export default defineConfig({
  testDir: "./tests",
  workers: 1,
  timeout: 30000,
  reporter: "list",
  webServer: {
    command: "python3 ../scripts/test-server.py",
    url: `http://127.0.0.1:${port}/healthz`,
    reuseExistingServer: false,
    timeout: 30000,
  },
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    viewport: { width: 1440, height: 1000 },
    launchOptions: {
      executablePath: process.env.PRISMGATE_BROWSER_PATH || undefined,
    },
  },
});
