import { defineConfig } from "@playwright/test";

// Uses the installed Chrome: nothing is downloaded, neither here nor in CI.
// Needs bin/rabbithole: run `make build` first.
export default defineConfig({
  testDir: "e2e",
  testMatch: "*.e2e.ts",
  outputDir: "e2e/out/results",
  workers: 1, // the tests of a file share one review
  timeout: 60_000,
  reporter: "list",
  use: { actionTimeout: 15_000, channel: "chrome", headless: true, screenshot: "only-on-failure", trace: "off" },
});
