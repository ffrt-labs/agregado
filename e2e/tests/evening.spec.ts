// The Evening Set (#311) against the fake Karakeep (cmd/fake-karakeep) that
// dev-safe runs. There is one set an evening and one database, so the tests
// follow one evening: each starts where the one before left the set.
import type { APIRequestContext, Page } from "@playwright/test";
import { test, expect } from "../fixtures";

const karakeep = process.env.E2E_KARAKEEP_URL!;

test.describe.configure({ mode: "serial" });
test.use({ viewport: { width: 390, height: 844 } });

const question = "What will you use from this?";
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
  // The seed has the first Goal (internal/seed), for a second one to match.
  await page.goto("/settings?tab=goals");
  const form = page.locator('form[action="/settings/goals"]');
  await form.getByLabel("Goal", { exact: true }).fill("Keep every page safe");
  await form.getByLabel("Why, in one line").fill("It is other people's HTML");
  await form.getByRole("button", { name: "Add as active" }).click();
  await expect(page.locator("ul.goals > li", { hasText: "Keep every page safe" })).toBeVisible();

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
  const hostile = page.locator('[data-item="2"]');
  await expect(hostile).toContainText("Text after the page claims to have ended.");
  expect(await hostile.locator(".copy :is(script, style, img, iframe, svg, form, input, button)").count()).toBe(0);
  expect(await hostile.locator(".copy a").evaluateAll((links) => links.map((a) => a.getAttribute("href")))).toEqual(["https://ok.example/page"]);
});

test("the places the Bookmarks leave go to two Discoveries, one of each kind", async ({ page }) => {
  await page.goto("/evening");
  await expect(page.locator("[data-item]")).toHaveCount(5);
  const fits = page.locator('[data-item="4"]');
  await expect(fits.locator("h1")).toHaveText("How to bake sourdough on weekends");
  await expect(fits.locator("header .flag")).toHaveText("Discovery from The Guardian. It fits your Goal: Bake sourdough");
  // What its Article says, from the stored Summary.
  await expect(fits.locator("p.claim").first()).toBeAttached();
  const surprise = page.locator('[data-item="5"]');
  await expect(surprise.locator("h1")).toHaveText("The last typewriter repair shop in the city");
  await expect(surprise.locator("header .flag")).toHaveText("Discovery from Morning Brief. A surprise, outside your usual topics");
  await expect(surprise.locator("a[data-original]")).toHaveAttribute("href", "https://crafts.example.com/typewriter-repair");
});

test.describe("without script", () => {
  test.use({ javaScriptEnabled: false });

  test("Done archives the Bookmark and asks what you will use, which can be left", async ({ page, request }) => {
    await page.goto("/evening");
    await expect(shown(page)).toHaveText("Sourdough at home, without the mystique");
    await page.getByRole("button", { name: "Done" }).click();
    await expect(shown(page)).toHaveText(question);
    await expect(page.getByText("Your Goal: Bake sourdough")).toBeVisible();
    await page.getByRole("link", { name: "Nothing this time" }).click();
    await expect(shown(page)).toHaveText('Why <b>every</b> page is "somebody\'s" page');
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
    await expect(shown(page)).toHaveText('Why <b>every</b> page is "somebody\'s" page');

    // It matches a Goal, so it asks. A double tap on Done must not answer.
    const sent: string[] = [];
    context.on("request", (r) => {
      if (r.method() === "POST" && r.url().endsWith("/takeaway")) sent.push(r.postData() ?? "");
    });
    await page.getByRole("button", { name: "Done" }).dblclick();
    await expect(shown(page)).toHaveText(question);
    await page.waitForTimeout(500);
    await expect(shown(page)).toHaveText(question);
    await fits(page);
    await page.getByRole("textbox", { name: question }).fill("Allow a list of tags, never block one");
    await page.getByRole("button", { name: "Save" }).click();
    await expect(shown(page)).toHaveText("The lighthouse keepers, a film in four parts");
    await expect(page.getByText("This one has no readable copy.")).toBeVisible();
    await expect(page.getByRole("link", { name: /^Read at films\.example/ })).toHaveAttribute("href", "https://www.films.example/archive/lighthouse");
    // The kept page is older than the Done.
    await page.reload();
    await expect(shown(page)).toHaveText("The lighthouse keepers, a film in four parts");
    await page.getByRole("button", { name: "Skip" }).click();
    await expect(shown(page)).toHaveText("How to bake sourdough on weekends");
    expect(await archived(request, "bk_hostile")).toBe(false);

    // Back online on another page: the worker or that page sends them.
    sent.length = 0; // tries that never left
    await context.setOffline(false);
    await page.goto("/");
    await expect.poll(() => archived(request, "bk_hostile")).toBe(true);
    expect(await archived(request, "bk_film")).toBe(false);
    await expect(async () => {
      await page.goto("/settings?tab=trial");
      await expect(page.getByText("1 Takeaway in all.")).toBeVisible({ timeout: 500 });
    }).toPass();
    await expect(page.locator("table.trial.weeks td")).toHaveText([/so far$/, /^1\s/, "1"]);
    await expect(page.locator(".nights .on")).toHaveCount(1);
    const takeaway = page.locator("ul.takeaways > li");
    await expect(takeaway).toHaveCount(1);
    await expect(takeaway).toContainText("Allow a list of tags, never block one");
    await expect(takeaway).toContainText("Keep every page safe");
    await expect(takeaway.getByRole("link")).toHaveAttribute("target", "_blank");
    await fits(page);
    // Later visits send nothing again.
    await page.goto("/evening");
    await page.goto("/");
    await page.waitForTimeout(500);
    expect(sent).toEqual(["text=Allow+a+list+of+tags%2C+never+block+one"]);
  });
});

test("the server knows it too, and after the last item the evening is over", async ({ page }) => {
  await page.goto("/evening");
  await expect(page.locator("[data-item]")).toHaveCount(2);
  await expect(shown(page)).toHaveText("How to bake sourdough on weekends");
  // Where items are longer than the screen, as here, Done is in the same place
  // on the next one: a double tap must not take that one too, unread.
  await page.setViewportSize({ width: 390, height: 300 });
  const box = (await page.getByRole("button", { name: "Done" }).boundingBox())!;
  const tap = () => page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await tap();
  await page.waitForTimeout(120);
  await tap();
  await expect(shown(page)).toHaveText("The last typewriter repair shop in the city");
  await page.waitForTimeout(100);
  await expect(shown(page)).toHaveText("The last typewriter repair shop in the city");
  await page.getByRole("button", { name: "Skip" }).click();
  await expect(shown(page)).toHaveText("That’s the evening");
  await expect(page.locator("main button:visible")).toHaveCount(0);
  await expect(page.getByRole("searchbox")).toHaveCount(0);

  await expect(async () => {
    await page.reload();
    await expect(page.locator("[data-item]")).toHaveCount(0, { timeout: 500 });
  }).toPass();
  await expect(shown(page)).toHaveText("That’s the evening");
  await fits(page);

  // The Goals tests that follow start with none.
  await page.goto("/settings?tab=goals");
  for (const title of ["Bake sourdough", "Keep every page safe"]) {
    const goal = page.locator("ul.goals > li", { hasText: title });
    await goal.getByText("Edit").click();
    await goal.getByRole("button", { name: "Remove Goal" }).click();
    await expect(goal).toHaveCount(0);
  }
});
