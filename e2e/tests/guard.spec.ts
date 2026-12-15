// The off-host guard itself (fixtures.ts): a page that asks anything of
// another host fails its test. test.fail() inverts the verdict, so this
// passes only while the guard still catches it.
import { test } from "../fixtures";

test.describe("the off-host guard", () => {
  test.fail(true, "a request off the app's host must fail the test");

  test("fails a test whose page loads a script from a CDN", async ({ page }) => {
    await page.goto("/");
    await page.evaluate(
      () =>
        new Promise<void>((resolve) => {
          const s = document.createElement("script");
          s.src = "https://cdn.example.com/htmx.min.js";
          s.onload = s.onerror = () => resolve();
          document.head.append(s);
        }),
    );
  });

  test("fails a test whose page fetches the app on another port", async ({ page, baseURL }) => {
    await page.goto("/");
    const other = new URL(baseURL!);
    other.port = String(Number(other.port || 80) + 1);
    await page.evaluate((url) => fetch(url, { mode: "no-cors" }).catch(() => {}), other.href);
  });
});
