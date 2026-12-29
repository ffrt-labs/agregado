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

test("the Coming Up tab leaves today's Edition for Coming Up; past Editions have none", async ({ page }) => {
  await page.goto("/editions");
  const past = await page.locator('main a[href^="/e/"]').first().getAttribute("href");
  await page.goto(past!);
  await expect(page.getByRole("navigation", { name: "Tags" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Coming Up" })).toHaveCount(0);

  await page.goto("/");
  const tab = page.getByRole("navigation", { name: "Tags" }).getByRole("link").nth(1);
  await expect(tab).toHaveText("Coming Up");
  await tab.click();
  await expect(page).toHaveURL(/\/coming-up$/);
  await expect(page.getByRole("heading", { level: 1, name: "Coming Up" })).toBeVisible();
});

test("Coming Up shows days, then runs still going, then what has no clear date", async ({ page }) => {
  await page.goto("/coming-up");
  const headings = await page.locator("main h2").allTextContents();
  expect(headings.slice(-2)).toEqual(["Still running", "Date unclear"]);
  const days = headings.slice(0, -2);
  expect(days.length).toBeGreaterThanOrEqual(2);
  for (const day of days) expect(day).toMatch(/^[A-Z][a-z]+day, [A-Z][a-z]+ \d{1,2}(, \d{4})?$/);
  const group = (name: string) => page.locator("main section", { has: page.getByRole("heading", { level: 2, name, exact: true }) });

  const concert = page.locator("main li", { hasText: "Organ music by candlelight" });
  await expect(concert.locator(".meta > span")).toHaveText(["19:30", "Lindenkirche", "Friedenau"]);
  await expect(concert).toContainText("Announced by Berlin This Week");
  await expect(concert.getByRole("link")).toHaveAttribute("href", "https://lindenkirche.example.org/orgel");
  // Each once: three days of one fair, and a run that opens in three days.
  await expect(page.locator("main li", { hasText: "Vintage print fair" })).toHaveCount(1);
  await expect(page.locator("main li", { hasText: "Ice rink on the square" })).toHaveCount(1);
  await expect(group("Still running")).not.toContainText("Ice rink on the square");

  await expect(group("Still running").locator(".title")).toHaveText(["Lantern garden", "Photographs of the Wall, 1961 to 1989"]);
  await expect(group("Still running").locator("li").first()).toContainText(/Until [A-Z][a-z]{2}, [A-Z][a-z]{2} \d/);
  await expect(group("Date unclear").locator("li")).toHaveCount(1);
  await expect(group("Date unclear")).toContainText("“an einem der nächsten Wochenenden”");
});

test.describe("with the service worker", () => {
  test.use({ serviceWorkers: "allow" });

  test("Coming Up reads offline from the last visit", async ({ page, context }) => {
    await page.goto("/coming-up");
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
    // The worker keeps the pages it fetches, so visit once more under it.
    await expect.poll(() => page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true);
    await page.reload();
    await context.setOffline(true);
    await page.reload();
    await expect(page.getByRole("heading", { level: 1, name: "Coming Up" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Organ music by candlelight" })).toBeVisible();
  });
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
  await expect(page.getByText("3 Outlets, 4 Voices, 1 Roundup, 1 Listings; 0 untyped, judged as Voices.")).toBeVisible();
  const row = page.locator("tr", { hasText: "Deutsche Welle" });
  await expect(row.getByRole("combobox")).toHaveValue("outlet");
});

test("Settings keep the weekend block's day", async ({ page }) => {
  await page.goto("/settings");
  await page.getByRole("navigation", { name: "Settings sections" }).getByRole("link", { name: "Weekend" }).click();
  const day = page.getByLabel("Send it with the Digest of");
  await expect(day.locator("option:checked")).toHaveText("Friday");
  await day.selectOption("Thursday");
  await page.locator("#tab-weekend").getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("status")).toHaveText("Weekend block settings saved.");
  await page.reload();
  await expect(day.locator("option:checked")).toHaveText("Thursday");
});

test("Settings keep the evening notification's time, and whether it is sent", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/settings?tab=evening");
  const at = page.getByLabel("At, Berlin time");
  const send = page.getByRole("checkbox", { name: "Send it" });
  const save = page.locator("#tab-evening").getByRole("button", { name: "Save" });
  await expect(at).toHaveValue("21:00");
  await expect(send).toBeChecked();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  // After midnight is allowed, but not the last half hour before 04:00.
  await at.fill("03:45");
  await save.click();
  expect(await at.evaluate((input: HTMLInputElement) => input.validity.valid)).toBe(false);
  await at.fill("00:30");
  await send.uncheck();
  await save.click();
  await expect(page.getByRole("status")).toHaveText("Evening notification saved.");
  await page.reload();
  await expect(at).toHaveValue("00:30");
  await expect(send).not.toBeChecked();

  await at.fill("21:00");
  await send.check();
  await save.click();
  await expect(page.getByRole("status")).toHaveText("Evening notification saved.");
});

test("Settings keep three active Goals and ask which to Park for a fourth", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/settings?tab=goals");
  const add = async (title: string) => {
    const form = page.locator('form[action="/settings/goals"]');
    await form.getByLabel("Goal", { exact: true }).fill(title);
    await form.getByLabel("Why, in one line").fill(`Because of ${title}`);
    await form.getByRole("button", { name: "Add as active" }).click();
  };
  const goal = (title: string) => page.locator("ul.goals > li", { hasText: title });
  // Start with none: the seed has one, and evening.spec.ts adds another if it
  // ran before.
  const goals = page.locator("ul.goals > li");
  for (let left = await goals.count(); left > 0; left--) {
    await goals.first().getByText("Edit").click();
    await goals.first().getByRole("button", { name: "Remove Goal" }).click();
    await expect(goals).toHaveCount(left - 1);
  }
  for (const title of ["Learn sailing", "Build a shed", "Read music"]) {
    await add(title);
    await expect(page.getByRole("status")).toHaveText("Goals saved. They apply from the next Evening Set.");
    await expect(goal(title).getByRole("button", { name: `Park ${title}` })).toBeVisible();
  }

  await add("Play chess");
  await expect(goal("Play chess")).toContainText("Which one should be Parked");
  await expect(goal("Play chess").getByRole("button", { name: "Park “Build a shed”" })).toBeInViewport();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await goal("Play chess").getByRole("button", { name: "Park “Build a shed”" }).click();
  await expect(goal("Play chess").getByRole("button", { name: "Park Play chess" })).toBeVisible();
  await expect(goal("Build a shed").getByRole("button", { name: "Make Build a shed active" })).toBeVisible();

  await goal("Build a shed").getByText("Edit").click();
  await goal("Build a shed").getByLabel("Goal", { exact: true }).fill("Build a bigger shed");
  await goal("Build a shed").getByRole("button", { name: "Save" }).click();
  await goal("Build a bigger shed").getByText("Edit").click();
  await goal("Build a bigger shed").getByRole("button", { name: "Remove Goal" }).click();
  await expect(page.getByRole("status")).toHaveText("Goal removed.");
  await expect(page.locator("ul.goals > li")).toHaveCount(3);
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
