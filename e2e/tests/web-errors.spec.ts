// Errors in the browser become Evidence (evidence/v1/README.md, "Web pages"),
// from the page to the log line, in the PWA, its service worker and the
// Newsletters app. It serves both apps itself (e2e/webapps), so it needs Go
// but not the seeded stack: with E2E_BASE_URL set to anything,
// `npx playwright test web-errors` runs it alone.
import { spawn, type ChildProcess } from "node:child_process";
import { dirname, join } from "node:path";
import { createInterface } from "node:readline";
import { test as base, expect, type Page, type Request } from "@playwright/test";

type Place = { code: string; cause: string; file?: string; func?: string };
type Apps = { pwa: string; newsletters: string; records: Place[] };

const appJS = "internal/pwa/static/app.js";
const swJS = "internal/pwa/static/sw.js";

// New apps for each test: the endpoint's rate limit is a process's.
const test = base.extend<{ apps: Apps }, { binary: string }>({
  binary: [
    async ({}, use, info) => {
      const binary = join(info.project.outputDir, "webapps");
      await run("go", ["build", "-o", binary, "./e2e/webapps"]);
      await use(binary);
    },
    // A worker's fixture has the first test's 30 seconds, and a build with
    // nothing in Go's cache takes longer.
    { scope: "worker", timeout: 300_000 },
  ],
  apps: async ({ binary }, use) => {
    const child = spawn(binary, { stdio: ["ignore", "pipe", "inherit"] });
    const records: Place[] = [];
    const apps = await new Promise<Apps>((resolve, reject) => {
      child.on("exit", () => reject(new Error("e2e/webapps ended")));
      createInterface({ input: child.stdout! }).on("line", (text) => {
        const line = JSON.parse(text);
        if (line.msg === "serving") resolve({ pwa: line.pwa, newsletters: line.newsletters, records });
        if (!line.evidence) return;
        const { code, cause, file, func, surface } = line.evidence;
        expect(surface).toBe("web");
        records.push({ code, cause, ...(file && { file }), ...(func && { func }) });
      });
    });
    await use(apps);
    child.kill();
  },
});

function run(command: string, args: string[]) {
  return new Promise<void>((resolve, reject) => {
    const child: ChildProcess = spawn(command, args, { cwd: join(dirname(__dirname), ".."), stdio: "inherit" });
    child.on("error", reject);
    child.on("exit", (status) => (status === 0 ? resolve() : reject(new Error(`${command} exited with ${status}`))));
  });
}

// Every report the browser sends, as it is on the wire.
function reports(page: Page) {
  const seen: Request[] = [];
  page.context().on("request", (r) => {
    if (new URL(r.url()).pathname === "/evidence") seen.push(r);
  });
  return seen;
}

// What the reports say. The browser tells the test of a request apart from
// sending it, so the app's log line can be here first: wait for all of them.
async function bodies(sent: Request[], apps: Apps) {
  await expect.poll(() => sent.length).toBeGreaterThanOrEqual(apps.records.length);
  return sent.map((r) => r.postDataJSON());
}

// Serves app.js with code added at its end.
async function withAppJS(page: Page, added: string) {
  await page.route("**/static/app.js", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, body: (await response.text()) + "\n" + added });
  });
}

const settle = (page: Page) => page.waitForTimeout(400);

test("a report holds the type, the script and the function, and no more", async ({ page, apps }) => {
  const sent = reports(page);
  await withAppJS(page, `function mark(title) { throw new TypeError("private: " + title + " at " + location.href); }
    setTimeout(() => mark("My reading list"));`);
  await page.goto(apps.pwa + "/editions?private=1");
  await expect.poll(() => apps.records).toEqual([{ code: "web.type_error", cause: "own", file: appJS, func: "mark" }]);
  expect(await bodies(sent, apps)).toEqual([{ type: "TypeError", file: "/static/app.js", func: "mark" }]);
  const headers = await sent[0].allHeaders();
  expect(headers).not.toHaveProperty("referer");
  expect(JSON.stringify(headers)).not.toContain("private");
});

test("what is thrown decides the code, for errors and rejections alike", async ({ page, apps }) => {
  await page.goto(apps.pwa + "/editions");
  const cases: [string, string, string][] = [
    // Made in the test's own code, so without a frame of the app: no file.
    [`new RangeError("x")`, "web.range_error", "unknown"],
    [`new URIError("x")`, "web.uri_error", "unknown"],
    [`new DOMException("x", "AbortError")`, "web.dom_exception", "unknown"],
    [`Object.assign(new Error("x"), { name: "My private list" })`, "web.other", "unknown"],
    [`"My private list"`, "web.other", "unknown"],
    [`undefined`, "web.other", "unknown"],
    [`{ get stack() { throw 1 }, message: "x" }`, "web.other", "unknown"],
  ];
  const wanted: Place[] = [];
  for (const [what, code, cause] of cases) {
    // Seven cases of one report each: the page and the endpoint take ten.
    const how = apps.records.length % 2 ? "throw what" : "Promise.reject(what)";
    await page.evaluate(`{ const what = ${what}; setTimeout(() => { ${how}; }); }`);
    wanted.push({ code, cause });
    await expect.poll(() => apps.records, what).toEqual(wanted);
  }
});

test("a broken or missing app.js does not stop the reporter", async ({ page, apps }) => {
  await page.route("**/static/app.js", (route) => route.fulfill({ contentType: "text/javascript", body: "let x = ;" }));
  await page.goto(apps.pwa + "/editions");
  await expect.poll(() => apps.records).toEqual([{ code: "web.syntax_error", cause: "own", file: appJS }]);

  await page.unroute("**/static/app.js");
  await page.route("**/static/app.js", (route) => route.abort());
  await page.goto(apps.pwa + "/editions");
  await settle(page);
  expect(apps.records, "a script that can't be fetched is no error in the code").toHaveLength(1);
  await page.evaluate(() => setTimeout(() => { throw new Error("x"); }));
  await expect.poll(() => apps.records.slice(1)).toEqual([{ code: "web.error", cause: "unknown" }]);
});

test("inline scripts, other origins and messages that look like frames give no place", async ({ page, apps }) => {
  const sent = reports(page);
  await page.goto(apps.pwa + "/editions");
  await page.evaluate((other) => {
    const later = (e: unknown) => setTimeout(() => { throw e; });
    const inline = document.createElement("script");
    inline.textContent = `setTimeout(function wire() { throw new Error("x"); })`;
    document.head.append(inline);
    const fake = new Error("x\n    at mark (" + location.origin + "/static/app.js:1:1)");
    later(fake);
    const foreign = new Error("x");
    foreign.stack = `Error: x\n    at mark (${other}/static/app.js:1:1)`;
    later(foreign);
    const extension = new Error("x");
    extension.stack = "Error: x\n    at mark (chrome-extension://abcdef/static/app.js:1:1)";
    later(extension);
  }, apps.newsletters);
  await expect.poll(() => apps.records.length).toBe(4);
  expect(apps.records).toEqual(Array(4).fill({ code: "web.error", cause: "unknown" }));
  expect(await bodies(sent, apps)).toEqual(Array(4).fill({ type: "Error", file: "", func: "" }));
});

// Only Chromium is installed for these tests, so the traces are written out.
test("stack traces of every browser are read", async ({ page, apps }) => {
  const sent = reports(page);
  await page.goto(apps.pwa + "/editions");
  const at = "/static/app.js:88:13";
  const traces: [string, string][] = [
    [`Error: mark\n    at Array.map (<anonymous>)\n    at async Shelf.open [as show] (ORIGIN${at})`, "Shelf.open"],
    [`Error: mark\n    at new Shelf (ORIGIN${at})`, "Shelf"],
    [`Error: mark\n    at HTMLFormElement.<anonymous> (ORIGIN${at})`, ""],
    [`Error: mark\n    at ORIGIN${at}`, ""],
    [`mark@ORIGIN${at}\nopen@ORIGIN${at}\n`, "mark"], // Firefox and Safari
    [`outer/wire/<@ORIGIN${at}\n`, "wire"],
    [`async*say@ORIGIN${at}\n`, "say"],
    [`@ORIGIN${at}\n`, ""],
    [`map@[native code]\nglobal code@ORIGIN${at}\n`, ""],
  ];
  for (const [stack] of traces) {
    await page.evaluate((stack) => {
      const e = new Error("mark");
      e.stack = stack.replaceAll("ORIGIN", location.origin);
      setTimeout(() => { throw e; });
    }, stack);
  }
  await expect.poll(() => sent.length).toBe(traces.length);
  expect(sent.map((r) => r.postDataJSON())).toEqual(traces.map(([, func]) => ({ type: "Error", file: "/static/app.js", func })));
});

test("a loop is cut off, in the page and across reloads", async ({ page, apps }) => {
  const sent = reports(page);
  await withAppJS(page, `setInterval(function mark() { throw new Error("x"); }, 1);`);
  await page.goto(apps.pwa + "/editions");
  await settle(page);
  // A minute may have turned meanwhile.
  expect(sent.length).toBeLessThanOrEqual(20);
  for (let i = 0; i < 3; i++) {
    await page.reload();
    await settle(page);
  }
  expect(apps.records.length).toBeGreaterThan(0);
  expect(apps.records.length).toBeLessThanOrEqual(11);
  await expect(page.getByRole("link", { name: "Agregado" })).toBeVisible();
});

test("a report that can't be sent is dropped in silence", async ({ page, apps }) => {
  const sent = reports(page);
  await page.route("**/evidence", (route) => route.abort());
  await page.goto(apps.pwa + "/editions");
  await page.evaluate(() => setTimeout(() => { throw new Error("x"); }));
  await expect.poll(() => sent.length).toBe(1);
  await page.evaluate(() => {
    self.fetch = () => { throw new Error("no fetch"); };
    setTimeout(() => { throw new Error("x"); });
  });
  await settle(page);
  expect(sent).toHaveLength(1);
  expect(apps.records).toEqual([]);
});

test.describe("the service worker", () => {
  test.use({ serviceWorkers: "allow" });

  async function installed(page: Page, apps: Apps) {
    const waiting = page.context().waitForEvent("serviceworker");
    await page.goto(apps.pwa + "/editions");
    const worker = await waiting;
    await page.evaluate(async () => {
      await navigator.serviceWorker.ready;
      if (!navigator.serviceWorker.controller) {
        await new Promise((r) => navigator.serviceWorker.addEventListener("controllerchange", r));
      }
    });
    return worker;
  }

  test("reports its own errors and rejections", async ({ page, apps }) => {
    const worker = await installed(page, apps);
    // sw.js's own function, given what it can't take.
    await worker.evaluate(() => { setTimeout(() => (self as any).cacheable(null)); });
    await expect.poll(() => apps.records).toEqual([{ code: "web.type_error", cause: "own", file: swJS, func: "cacheable" }]);
    apps.records.length = 0;
    // An address its message handler can't parse, in a promise given to
    // waitUntil.
    await page.evaluate(() => navigator.serviceWorker.controller!.postMessage({ type: "precache", urls: ["https://"] }));
    await expect.poll(() => apps.records).toEqual([{ code: "web.type_error", cause: "own", file: swJS }]);
  });

  test("neither keeps reports nor sends them later", async ({ page, apps, context }) => {
    await installed(page, apps);
    await context.setOffline(true);
    await page.reload(); // from the worker's cache
    await expect(page.getByRole("link", { name: "Agregado" })).toBeVisible();
    await page.evaluate(() => setTimeout(() => { throw new Error("x"); }));
    await settle(page);
    await context.setOffline(false);
    await page.reload();
    await page.evaluate(() => setTimeout(() => { throw new RangeError("x"); }));
    await expect.poll(() => apps.records).toEqual([{ code: "web.range_error", cause: "unknown" }]);
    const kept = await page.evaluate(async () => {
      const urls: string[] = [];
      for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) urls.push(new URL(r.url).pathname);
      return urls;
    });
    expect(kept).toContain("/static/app.js");
    expect(kept).not.toContain("/evidence");
  });

  test("an install that can't reach Agregado is no error", async ({ page, apps, context }) => {
    let refused = 0;
    await context.route("**/static/icon-192.png", (route) => {
      if (!route.request().serviceWorker()) return route.continue();
      refused++;
      return route.abort();
    });
    await page.goto(apps.pwa + "/editions");
    await expect.poll(() => refused).toBeGreaterThan(0);
    await settle(page);
    expect(apps.records).toEqual([]);
    expect(await page.evaluate(async () => (await navigator.serviceWorker.getRegistration())?.active ?? null)).toBeNull();
  });
});

test("the Newsletters app reports what its scripts throw, and they still work", async ({ page, apps, context }) => {
  await page.goto(apps.newsletters + "/sources/new");
  await page.getByLabel("Display name").fill("Größe & Shelf");
  await expect(page.getByLabel("Alias")).toHaveValue("grosse-shelf");
  await page.evaluate(() => { (String.prototype as any).normalize = undefined; });
  await page.getByLabel("Display name").fill("Another");
  await expect.poll(() => apps.records).toEqual([
    { code: "web.type_error", cause: "own", file: "internal/bridgeadmin/static/add.js", func: "suggest" },
  ]);

  await context.grantPermissions(["clipboard-read", "clipboard-write"], { origin: apps.newsletters });
  await page.goto(apps.newsletters + "/");
  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("shelf-weekly@news.example.com");
  expect(apps.records).toHaveLength(1);
});
