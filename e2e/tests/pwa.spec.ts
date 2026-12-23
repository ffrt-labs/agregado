// Smoke tests of the PWA against the seed (#271, internal/seed/fixtures):
// each page renders seeded content, a vote round-trips, and the fixture's
// off-host guard holds on every one. Ids and the Edition's date come from the
// pages, never from the seed's internals.
import { test, expect } from "../fixtures";

const longDate = /^(Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday), [A-Z][a-z]+ \d{1,2}, \d{4}$/;

test("the Edition shows today's Headlines and For you", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(longDate);
  await expect(page.getByText(/^\d+ of \d+ stories cleared the bar$/)).toBeVisible();
  const all = page.locator("#all");
  await expect(all.getByRole("heading", { name: "Headlines" })).toBeVisible();
  await expect(all.getByRole("link", { name: "Bundestag passes the heating law" })).toBeVisible();
  await expect(all.getByRole("heading", { name: "For you" })).toBeVisible();
});

test("seeded Articles keep their real URLs and are named by their Outlet", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#tag-personal").getByText("theguardian.com", { exact: true })).toBeAttached();
  await expect(page.locator("#tag-health").getByText("lemonde.fr", { exact: true })).toBeAttached();
  await expect(page.locator("main")).not.toContainText("127.0.0.1");
});

test("Past Editions lists today's, which opens as it was sent", async ({ page }) => {
  await page.goto("/editions");
  await expect(page.getByRole("heading", { name: "Past Editions" })).toBeVisible();
  const edition = page.locator('main a[href^="/e/"]').first();
  const href = await edition.getAttribute("href");
  expect(href).toMatch(/^\/e\/\d{4}-\d{2}-\d{2}$/);
  await edition.click();
  await expect(page).toHaveURL(href!);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(longDate);
  await expect(page.locator("#all").getByRole("link", { name: "Bundestag passes the heating law" })).toBeVisible();
});

test("Search finds a seeded Story", async ({ page }) => {
  await page.goto("/");
  const box = page.getByRole("searchbox", { name: "Search past Editions" });
  await box.fill("heating law");
  await box.press("Enter");
  await expect(page).toHaveURL(/\/search\?q=heating\+law$/);
  await expect(page.getByRole("heading", { name: "Search past Editions" })).toBeVisible();
  await expect(page.locator("main").getByRole("link", { name: "Bundestag passes the heating law" }).first()).toBeVisible();
});

test("an Article page shows its claims and where to read it", async ({ page }) => {
  await page.goto("/");
  await page.locator("#all").getByRole("link", { name: "Louvre reopens its restored Egyptian gallery" }).click();
  await expect(page).toHaveURL(/\/articles\/[0-9a-f-]{36}$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Louvre reopens its restored Egyptian gallery");
  await expect(page.getByText(/Egyptian antiquities gallery after a two-year restoration/)).toBeVisible();
  await expect(page.getByRole("link", { name: /^Read at lemonde\.fr/ })).toBeVisible();
});

test("a Story page shows its Write-up and the Sources that covered it", async ({ page }) => {
  await page.goto("/");
  await page.locator("#all").getByRole("link", { name: "Bundestag passes the heating law" }).click();
  await expect(page).toHaveURL(/\/e\/\d{4}-\d{2}-\d{2}\/s\/[0-9a-f-]{36}$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Bundestag passes the heating law");
  await expect(page.getByRole("heading", { name: "Summary" })).toBeVisible();
  const sources = page.locator("section", { has: page.getByRole("heading", { name: "Sources" }) });
  await expect(sources).toContainText("Deutsche Welle");
  await expect(sources).toContainText("The Guardian");
});

test("Settings lists the seeded Sources with their types", async ({ page }) => {
  await page.goto("/settings");
  await expect(page.getByRole("heading", { level: 1, name: "Settings" })).toBeVisible();
  await expect(page.getByText("3 Outlets, 4 Voices, 1 Roundup, 0 Listings; 0 untyped, judged as Voices.")).toBeVisible();
  const row = page.locator("tr", { hasText: "Deutsche Welle" });
  await expect(row.getByRole("combobox")).toHaveValue("outlet");
});

test("/r/{id} records the read and redirects to the Article's canonical URL", async ({ page, request }) => {
  await page.goto("/");
  const title = "EU publishes guidance on general-purpose AI models";
  const item = page.locator("#all li", { has: page.getByRole("link", { name: title }) });
  await expect(item).not.toHaveClass(/\bread\b/);
  const href = await item.getByRole("link", { name: title }).getAttribute("href");
  const id = href!.replace("/articles/", "");

  // Not followed: the canonical URL is off the app's host.
  const res = await request.get(`/r/${id}`, { maxRedirects: 0 });
  expect(res.status()).toBe(302);
  const location = new URL(res.headers()["location"]);
  expect(location.hostname).toBe("www.theguardian.com");

  await page.reload();
  await expect(item).toHaveClass(/\bread\b/);
});

test("a vote on an Article is saved and shows after a reload", async ({ page }) => {
  await page.goto("/");
  await page.locator("#all").getByRole("link", { name: "Louvre reopens its restored Egyptian gallery" }).click();
  const votes = page.getByRole("region", { name: "Vote" });
  const down = votes.getByRole("button", { name: "▼ Less like this" });
  const up = votes.getByRole("button", { name: "▲ More like this" });
  await expect(down).toHaveAttribute("aria-pressed", "false");

  await down.click();
  await expect(down).toHaveAttribute("aria-pressed", "true");
  await page.reload();
  await expect(down).toHaveAttribute("aria-pressed", "true");
  await expect(up).toHaveAttribute("aria-pressed", "false");

  await up.click();
  // The vote posts and redirects back: wait for that page before reloading,
  // or the reload races the navigation and Chrome detaches the page.
  await expect(up).toHaveAttribute("aria-pressed", "true");
  await page.reload();
  await expect(up).toHaveAttribute("aria-pressed", "true");
  await expect(down).toHaveAttribute("aria-pressed", "false");
});
