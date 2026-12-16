// The test every spec imports: Playwright's, plus an automatic off-host
// guard. The PWA has no CDN or third-party dependency, and
// this keeps it so: any request whose host is not the app's is aborted,
// recorded, and fails the test that made it.
import { test as base, expect } from "@playwright/test";

export const test = base.extend<{ offHost: string[] }>({
  offHost: [
    async ({ context, baseURL }, use) => {
      const app = new URL(baseURL!).host;
      const seen: string[] = [];
      await context.route("**/*", (route) => {
        const url = new URL(route.request().url());
        if (url.host === app) return route.continue();
        seen.push(url.href);
        return route.abort("blockedbyclient");
      });
      await use(seen);
      expect(seen, `requests off ${app}`).toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };
