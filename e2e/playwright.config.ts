// Playwright smoke tests of the PWA (#274) and the offline pipeline (#275), run by `make e2e` against the
// seeded dev-safe stack it boots (scripts/e2e.sh sets E2E_BASE_URL).
import { defineConfig, devices } from "@playwright/test";

const baseURL = process.env.E2E_BASE_URL;
if (!baseURL) {
  throw new Error("E2E_BASE_URL is unset; run the suite with `make e2e`");
}

export default defineConfig({
  testDir: "tests",
  // One seeded database: the vote test writes to it, so run in order.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: 0,
  // A missing snapshot is written locally and fails; CI never writes one.
  updateSnapshots: process.env.CI ? "none" : "missing",
  // In CI (#276) the HTML report and the failure screenshots in test-results/
  // are uploaded as an artifact when the job fails.
  reporter: process.env.CI ? [["list"], ["github"], ["html", { open: "never" }]] : "list",
  expect: { toMatchAriaSnapshot: { pathTemplate: "{testDir}/__snapshots__/{arg}{ext}" } },
  use: {
    baseURL,
    trace: "off",
    screenshot: process.env.CI ? "only-on-failure" : "off",
    video: "off",
    // The service worker would answer some requests from its cache, out of
    // sight of the off-host guard; block it so every request goes past it.
    serviceWorkers: "block",
  },
  // The pipeline test (#275) builds an Edition newer than the seed's, which
  // then is the PWA's current one, so it runs after the smoke tests that
  // read the seed's.
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"] }, testIgnore: "pipeline.spec.ts" },
    { name: "pipeline", use: { ...devices["Desktop Chrome"] }, testMatch: "pipeline.spec.ts", dependencies: ["chromium"] },
  ],
});
