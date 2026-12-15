// The offline pipeline (#275), the default replacement for the live
// n8n/scripts/verify-ingest.sh: this test plays n8n against the seeded
// dev-safe stack. It posts a new Article (and a second Outlet's report of the
// same event, so the two make a Story) to the private enrich endpoint, checks
// it is stored, enriched by the fake provider and in a Story, builds the next
// day's Digest through the private digests endpoint, and finds the Article in
// that Edition in the PWA and in the Digest's HTML.
//
// It runs in the "pipeline" project, after the smoke tests: its Edition is
// newer than the seed's, so it becomes the PWA's current one.
import { test, expect } from "../fixtures";

const secret = process.env.E2E_ENRICHMENT_SECRET ?? "";
const headers = { "X-Enrichment-Secret": secret };

// Real URLs, as n8n sends them: Enrichment uses bridge_content and never
// fetches, and a Write-up's fetch goes through dev-safe's HTTP(S)_PROXY to a
// closed local port, so nothing leaves the machine.
const title = "Norway opens the first offshore carbon storage site in the North Sea";
const lead = "Norway opened the first offshore carbon storage site in the North Sea on Monday.";
const reports = [
  {
    entry_id: 995001, source_id: "9001", author: "DW staff",
    canonical_url: "https://www.dw.com/en/norway-offshore-carbon-storage/a-2001",
    title,
    bridge_content: `${lead} The site stores carbon dioxide captured at European factories under the seabed, and Norway says it can hold five million tonnes a year.`,
  },
  {
    entry_id: 995002, source_id: "9002", author: "Jon Henley",
    canonical_url: "https://www.theguardian.com/world/2026/dec/norway-offshore-carbon-storage",
    title,
    bridge_content: `${lead} The site stores carbon dioxide captured at European factories under the seabed, and Norway says it holds five million tonnes a year.`,
  },
];

test("an Article posted as n8n does reaches the Edition and the Digest", async ({ page, request }) => {
  expect(secret, "E2E_ENRICHMENT_SECRET is unset; run the suite with `make e2e`").not.toBe("");

  const ids: string[] = [];
  await test.step("the enrich endpoint stores and enriches each report", async () => {
    for (const report of reports) {
      const res = await request.post("/api/private/articles/enrich", { headers, data: report });
      expect(res.status(), await res.text()).toBe(201);
      const body = await res.json();
      expect(body).toMatchObject({ created: true, status: "complete" });
      ids.push(body.id);
    }
  });
  const [id] = ids;

  await test.step("the Article page shows its Summary, category and score", async () => {
    await page.goto(`/articles/${id}`);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
    await expect(page.locator(".claim")).toHaveText([title, lead]);
    const meta = page.locator("header .meta > span");
    await expect(meta.filter({ hasText: /^dw\.com$/ })).toHaveCount(1);
    // A category is a lower-case slug, unlike the Outlet (dotted) and the
    // Kind (capitalised).
    await expect(meta.filter({ hasText: /^[a-z][a-z-]*$/ })).toHaveCount(1);
    await expect(meta.filter({ hasText: /Score [1-5]\/5/ })).toHaveCount(1);
  });

  // The seed's Edition is the newest; the next day is free, and its window
  // starts where the seed's ended, so it holds what was posted since.
  const seeded = await page.goto("/editions").then(() => page.locator('main a[href^="/e/"]').first().getAttribute("href"));
  const next = new Date(`${seeded!.slice("/e/".length)}T00:00:00Z`);
  next.setUTCDate(next.getUTCDate() + 1);
  const day = next.toISOString().slice(0, 10);

  let digest: { HTML: string; Items: { ID: string; Kind?: string; Title: string; Sources?: string[] }[] };
  await test.step(`the digests endpoint builds the ${day} Digest with the Article's Story`, async () => {
    const res = await request.post(`/api/private/digests/${day}`, { headers });
    expect(res.status(), await res.text()).toBe(201);
    digest = await res.json();
    const story = digest.Items.find((item) => item.Title === title);
    expect(story, "the Digest's items").toBeDefined();
    expect(story).toMatchObject({ Kind: "story", Sources: expect.arrayContaining(["Deutsche Welle", "The Guardian"]) });

    await page.goto(`/stories/${story!.ID}`);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
    // The Write-up the Digest wrote cites both members, and its Sources
    // list links them.
    for (const member of ids) {
      await expect(page.locator(`main a[href="/articles/${member}"]`).first()).toBeAttached();
    }
  });

  await test.step("the PWA shows the Edition with the Article's Story", async () => {
    await page.goto(`/e/${day}`);
    await expect(page.locator("#all").getByRole("link", { name: title })).toBeVisible();
    await page.goto("/");
    await expect(page.locator("#all").getByRole("link", { name: title })).toBeVisible();
  });

  await test.step("the Digest HTML renders the Article's Story", async () => {
    await page.setContent(digest.HTML);
    await expect(page.getByRole("link", { name: title }).first()).toBeVisible();
  });
});
