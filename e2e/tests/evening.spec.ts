// The Evening Set (#311) against the fake Karakeep (cmd/fake-karakeep) that
// dev-safe runs. There is one set an evening and one database, so the tests
// follow one evening: each starts where the one before left the set.
import type { APIRequestContext, Page } from "@playwright/test";
import { test, expect } from "../fixtures";

const karakeep = process.env.E2E_KARAKEEP_URL!;

test.describe.configure({ mode: "serial" });
test.use({ viewport: { width: 390, height: 844 } });

const shown = (page: Page) => page.locator("main h1:visible");
const archived = async (request: APIRequestContext, id: string) => {
  const response = await request.get(`${karakeep}/api/v1/bookmarks/${id}`, { headers: { Authorization: "Bearer fake" } });
  return (await response.json()).archived as boolean;
};
// Nothing is wider than the phone, a narrow one included.
const fits = async (page: Page) => {
  for (const width of [360, 390]) {
    await page.setViewportSize({ width, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  }
};

test("with Karakeep down there is no set yet, and the page says why", async ({ page, request }) => {
  await request.put(`${karakeep}/fake/down`);
  try {
    await page.goto("/");
    await page.getByRole("banner").getByRole("link", { name: "Evening" }).click();
    await expect(shown(page)).toHaveText("Tonight’s set can’t be made yet");
    await expect(page.locator("main")).not.toContainText("127.0.0.1");
    await fits(page);
  } finally {
    await request.delete(`${karakeep}/fake/down`);
  }
});

test("the first item is the one that matches a Goal, made safe to read", async ({ page }) => {
  await page.goto("/settings?tab=goals");
  const form = page.locator('form[action="/settings/goals"]');
  await form.getByLabel("Goal", { exact: true }).fill("Bake sourdough");
  await form.getByLabel("Why, in one line").fill("For the weekends");
  await form.getByRole("button", { name: "Add as active" }).click();
  await expect(page.getByRole("status")).toContainText("Goals saved");

  await page.goto("/evening");
  await expect(shown(page)).toHaveText("Sourdough at home, without the mystique");
  await expect(page.getByText("For your Goal: Bake sourdough")).toBeVisible();
  await expect(page.locator(".why:visible")).toContainText("The schedule in the middle is the part to try.");
  await expect(page.locator("main")).not.toContainText("todoist");
  await expect(page.getByRole("heading", { name: "A schedule for a working week" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Done" })).toBeInViewport();
  await fits(page);

  // The set is one page, so the hostile one is on it, though not shown. The
  // off-host guard fails this test if its image, frame or style loads.
  await expect(page).toHaveTitle("Evening Set · Agregado");
  const hostile = page.locator('[data-item="3"]');
  await expect(hostile).toContainText("Text after the page claims to have ended.");
  expect(await hostile.locator(".copy :is(script, style, img, iframe, svg, form, input, button)").count()).toBe(0);
  expect(await hostile.locator(".copy a").evaluateAll((links) => links.map((a) => a.getAttribute("href")))).toEqual(["https://ok.example/page"]);

  await page.goto("/settings?tab=goals");
  const goal = page.locator("ul.goals > li", { hasText: "Bake sourdough" });
  await goal.getByText("Edit").click();
  await goal.getByRole("button", { name: "Remove Goal" }).click();
  await expect(page.getByRole("status")).toHaveText("Goal removed.");
});

test.describe("without script", () => {
  test.use({ javaScriptEnabled: false });

  test("Done goes to the next item, and archives the Bookmark", async ({ page, request }) => {
    await page.goto("/evening");
    await expect(shown(page)).toHaveText("Sourdough at home, without the mystique");
    await page.getByRole("button", { name: "Done" }).click();
    await expect(shown(page)).toHaveText("The lighthouse keepers, a film in four parts");
    await expect(page.getByText("This one has no readable copy.")).toBeVisible();
    await expect(page.getByRole("link", { name: /^Read at films\.example/ })).toHaveAttribute("href", "https://www.films.example/archive/lighthouse");
    expect(await archived(request, "bk_sourdough")).toBe(true);
  });
});

test.describe("with the service worker", () => {
  test.use({ serviceWorkers: "allow" });

  test("the set reads offline, and what is done with it is sent later", async ({ page, context, request }) => {
    await page.goto("/evening");
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
    await expect.poll(() => page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true);
    await page.reload();
    await context.setOffline(true);
    await page.reload();
    await expect(shown(page)).toHaveText("The lighthouse keepers, a film in four parts");
    await page.getByRole("button", { name: "Skip" }).click();
    await expect(shown(page)).toHaveText('Why <b>every</b> page is "somebody\'s" page');
    // The kept page is older than the Skip.
    await page.reload();
    await expect(shown(page)).toHaveText('Why <b>every</b> page is "somebody\'s" page');
    await page.getByRole("button", { name: "Done" }).click();
    await expect(shown(page)).toHaveText("Partial indexes, and when they pay");
    expect(await archived(request, "bk_hostile")).toBe(false);

    // Back online on another page: the worker or that page sends them.
    await context.setOffline(false);
    await page.goto("/");
    await expect.poll(() => archived(request, "bk_hostile")).toBe(true);
    expect(await archived(request, "bk_film")).toBe(false);
  });
});

test("the server knows it too, and after the last item the evening is over", async ({ page }) => {
  await page.goto("/evening");
  await expect(page.locator("[data-item]")).toHaveCount(2);
  await expect(shown(page)).toHaveText("Partial indexes, and when they pay");
  // Where items are longer than the screen, as here, Done is in the same place
  // on the next one: a double tap must not take that one too, unread.
  await page.setViewportSize({ width: 390, height: 300 });
  const box = (await page.getByRole("button", { name: "Done" }).boundingBox())!;
  const tap = () => page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await tap();
  await page.waitForTimeout(120);
  await tap();
  await expect(shown(page)).toHaveText("Seven lakes in a day");
  await page.waitForTimeout(100);
  await expect(shown(page)).toHaveText("Seven lakes in a day");
  await page.getByRole("button", { name: "Skip" }).click();
  await expect(shown(page)).toHaveText("That’s the evening");
  await expect(page.locator("main button:visible")).toHaveCount(0);

  await expect(async () => {
    await page.reload();
    await expect(page.locator("[data-item]")).toHaveCount(0, { timeout: 500 });
  }).toPass();
  await expect(shown(page)).toHaveText("That’s the evening");
  await fits(page);
});
