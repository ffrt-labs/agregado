// The Digest email as `make digest-preview` renders it from fixtures (#212),
// checked against a committed aria snapshot: what a screen reader (and a
// reader) gets from the email, not its markup. scripts/e2e.sh renders it into
// E2E_DIGEST_PREVIEW; `make e2e ARGS=--update-snapshots` rewrites the snapshot.
import { readFileSync } from "node:fs";
import { test, expect } from "../fixtures";

test("the Digest email reads as its snapshot", async ({ page }) => {
  const file = process.env.E2E_DIGEST_PREVIEW;
  expect(file, "E2E_DIGEST_PREVIEW is unset; run the suite with `make e2e`").toBeTruthy();
  await page.setContent(readFileSync(file!, "utf8"));
  await expect(page.locator("body")).toMatchAriaSnapshot({ name: "digest-preview.aria.yml" });
});
