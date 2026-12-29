const test = require("node:test");
const assert = require("node:assert/strict");
const { pickLink, looksSecret, saveLinks, failuresToReport, failureMessage, SAVED } = require("../src/savedlinks");

const env = { TODOIST_API_TOKEN: "tt", TODOIST_INBOX_PROJECT_ID: "inbox", KARAKEEP_ADDRESS: "http://karakeep:3000/", KARAKEEP_API_KEY: "kk" };
const task = (over) => ({ id: "1", content: "https://a.com/x", description: "", labels: [], parent_id: null, due: null, ...over });

// Both services in memory. `fail(method, path)` returns an error to throw.
function fake({ tasks = [], comments = {}, bookmarks = [], fail = () => null, pageSize = 200 } = {}) {
	const calls = [];
	const closed = [];
	const http = async ({ method, url, headers, qs = {}, body }) => {
		const isTodoist = url.startsWith("https://api.todoist.com/api/v1");
		const path = isTodoist ? url.slice(30) : url.replace("http://karakeep:3000/api/v1", "");
		calls.push(`${method} ${path}`);
		assert.equal(headers.Authorization, isTodoist ? "Bearer tt" : "Bearer kk");
		const err = fail(method, path);
		if (err) throw err;
		if (isTodoist && path === "/tasks") {
			assert.equal(qs.project_id, "inbox");
			const from = Number(qs.cursor || 0);
			const open = tasks.filter((t) => !closed.includes(t.id));
			return { results: open.slice(from, from + pageSize), next_cursor: from + pageSize < open.length ? String(from + pageSize) : null };
		}
		if (path === "/comments" && method === "GET") return { results: (comments[qs.task_id] || []).map((content) => ({ content })), next_cursor: null };
		if (path === "/comments") { (comments[body.task_id] ||= []).push(body.content); return { id: "c" }; }
		if (path.endsWith("/close")) { closed.push(path.split("/")[2]); return ""; }
		if (path === "/bookmarks/check-url") { const b = bookmarks.find((x) => x.url === qs.url); return { bookmarkId: b ? b.id : null }; }
		if (path === "/bookmarks") { const b = { id: `b${bookmarks.length + 1}`, ...body }; bookmarks.push(b); return b; }
		const b = bookmarks.find((x) => path === `/bookmarks/${x.id}`);
		if (method === "PATCH") Object.assign(b, body);
		return { ...b };
	};
	return { http, calls, closed, comments, bookmarks };
}
const run = (f) => saveLinks({ http: f.http, env });

test("pickLink takes a task that is only a link, without a label", () => {
	assert.equal(pickLink(task()).url, "https://a.com/x");
	const md = pickLink(task({ content: "[A title](https://a.com/x)" }));
	assert.deepEqual([md.url, md.title, md.words], ["https://a.com/x", "A title", ""]);
	assert.equal(pickLink(task({ content: " https://a.com/x. " })).url, "https://a.com/x");
});

test("pickLink takes a link with words only with @read, and keeps the words", () => {
	const content = "for the queue idea https://a.com/x";
	assert.equal(pickLink(task({ content })), null);
	assert.equal(pickLink(task({ content, labels: ["Read"] })).words, "for the queue idea");
});

test("pickLink falls back to the description for @read", () => {
	const got = pickLink(task({ content: "Queues", description: "see https://a.com/q", labels: ["read"] }));
	assert.deepEqual([got.url, got.words], ["https://a.com/q", "Queues"]);
});

test("pickLink leaves everything else in the Inbox", () => {
	for (const over of [
		{ content: "Buy milk" },
		{ content: "Buy [this](https://a.com)" },
		{ content: "https://a.com https://b.com" },
		{ content: "https://a.com https://b.com", labels: ["read"] },
		{ content: "no link", labels: ["read"] },
		{ labels: ["idea"] },
		{ labels: ["someday"] },
		{ parent_id: "9" },
		{ due: { is_recurring: true } },
		{ content: "https://maps.app.goo.gl/abc" },
		{ content: "[Place](https://www.google.com/maps/place/x)" },
	]) assert.equal(pickLink(task(over)), null, JSON.stringify(over));
	assert.ok(pickLink(task({ content: "https://maps.app.goo.gl/abc", labels: ["read"] })), "@read asks for a map link");
});

test("looksSecret flags credentials and lets ordinary links through", () => {
	for (const s of ["password: hunter2", "PIN 1234: PIN=1234", "Voucher: ABCD", "DE89 3704 0044 0532 0130 00", "4111 1111 1111 1111", "key sk1234567890abcdefABCDEF12", "https://me:pw@host.com/x", "[API key: ab12cd34](https://a.com)"])
		assert.equal(looksSecret([s]), true, s);
	for (const s of ["https://a.com/2f9c1b7e4d8a4c0f9e1b2d3c4f5a6b7c?token=abc123", "[Token: what it is](https://a.com)", "for the agregado queue idea", "How passwords work", "", undefined])
		assert.equal(looksSecret([s]), false, String(s));
});

test("a link is saved with why, then the task is commented on and completed, in that order", async () => {
	const f = fake({
		tasks: [task({ content: "for the queue idea [T](https://a.com/x)", labels: ["read"], description: "more" }), task({ id: "2", parent_id: "1", content: "chapter 3" })],
		comments: { 1: ["nice"] },
	});
	const report = await run(f);
	assert.deepEqual(report, { saved: [{ task: "1", bookmark: "b1" }], secrets: 0, failures: [] });
	const [b] = f.bookmarks;
	assert.deepEqual([b.type, b.url, b.title, b.source], ["link", "https://a.com/x", "T", "api"]);
	assert.equal(b.note, "for the queue idea\n\nmore\n\n- chapter 3\n- Comment: nice\n\ntodoist:1\ntodoist-subtasks:2");
	assert.deepEqual(f.calls.slice(-3), ["POST /bookmarks", "POST /comments", "POST /tasks/1/close"]);
});

test("a link saved before keeps its note and gets no second Bookmark", async () => {
	const f = fake({ tasks: [task()], bookmarks: [{ id: "old", url: "https://a.com/x", note: "mine" }] });
	await run(f);
	assert.equal(f.bookmarks.length, 1);
	assert.equal(f.bookmarks[0].note, "mine\n\ntodoist:1");
	assert.deepEqual(f.closed, ["1"]);
});

test("a link saved again after it was read comes back: un-archived with its new marker", async () => {
	const f = fake({ tasks: [task()], bookmarks: [{ id: "old", url: "https://a.com/x", note: "todoist:7", archived: true }] });
	await run(f);
	assert.deepEqual(f.bookmarks[0], { id: "old", url: "https://a.com/x", note: "todoist:7\n\ntodoist:1", archived: false });
	assert.deepEqual(f.closed, ["1"]);
});

test("a link read before its task could be completed stays archived", async () => {
	const f = fake({ tasks: [task()], bookmarks: [{ id: "old", url: "https://a.com/x", note: "todoist:1", archived: true }] });
	await run(f);
	assert.equal(f.bookmarks[0].archived, true);
	assert.deepEqual(f.closed, ["1"]);
});

test("the task stays open when Karakeep keeps the Bookmark archived", async () => {
	const f = fake({ tasks: [task()], bookmarks: [{ id: "old", url: "https://a.com/x", archived: true }] });
	const http = async (o) => {
		if (o.method === "PATCH") delete o.body.archived;
		return f.http(o);
	};
	const report = await saveLinks({ http, env });
	assert.deepEqual(f.closed, []);
	assert.deepEqual(report.failures, [{ key: "1", step: "save to Karakeep", error: "Karakeep did not un-archive the bookmark" }]);
});

test("a run that failed to complete the task is finished by the next, with no duplicate", async () => {
	let down = true;
	const f = fake({ tasks: [task()], fail: (m, p) => (down && p.endsWith("/close") ? { httpCode: "503" } : null) });
	const first = await run(f);
	assert.deepEqual(first.failures, [{ key: "1", step: "complete the task (the link is saved)", error: "HTTP 503" }]);
	down = false;
	await run(f);
	assert.equal(f.bookmarks.length, 1);
	assert.equal(f.bookmarks[0].note, "todoist:1");
	assert.deepEqual(f.comments["1"], [`${SAVED} b1`]);
	assert.deepEqual(f.closed, ["1"]);
});

test("todoist:1 is not mistaken for todoist:12", async () => {
	const f = fake({ tasks: [task()], bookmarks: [{ id: "old", url: "https://a.com/x", note: "todoist:12" }] });
	await run(f);
	assert.equal(f.bookmarks[0].note, "todoist:12\n\ntodoist:1");
});

test("when Karakeep fails the task is not touched and the others still run", async () => {
	const f = fake({ tasks: [task(), task({ id: "2", content: "https://b.com" })] });
	const http = async (o) => {
		if (o.body && o.body.url === "https://a.com/x") throw Object.assign(new Error("400 https://a.com/x"), { httpCode: "400" });
		return f.http(o);
	};
	const report = await saveLinks({ http, env });
	assert.deepEqual(f.closed, ["2"]);
	assert.equal(f.comments["1"], undefined);
	assert.deepEqual(report.failures, [{ key: "1", step: "save to Karakeep", error: "HTTP 400" }]);
});

test("an answer with no bookmark id is a failure, not a save", async () => {
	const f = fake({ tasks: [task()] });
	const http = async (o) => (o.method === "POST" && o.url.endsWith("/bookmarks") ? "<html>" : f.http(o));
	const report = await saveLinks({ http, env });
	assert.deepEqual(f.closed, []);
	assert.equal(report.failures[0].error, "Karakeep answered without a bookmark");
});

test("a secret in a comment keeps the whole task out of Karakeep", async () => {
	const f = fake({ tasks: [task()], comments: { 1: ["password: hunter2"] } });
	const report = await run(f);
	assert.equal(report.secrets, 1);
	assert.equal(f.calls.some((c) => c.includes("bookmarks") || c.startsWith("POST")), false);
	assert.doesNotMatch(JSON.stringify(report), /hunter2/);
});

test("every page of the Inbox is read", async () => {
	const f = fake({ tasks: ["1", "2", "3"].map((id) => task({ id, content: `https://a.com/${id}` })), pageSize: 2 });
	assert.equal((await run(f)).saved.length, 3);
});

test("an unreadable Inbox is one failure; missing configuration throws", async () => {
	const report = await run(fake({ fail: () => ({ code: "ECONNREFUSED" }) }));
	assert.deepEqual(report.failures, [{ key: "inbox", step: "read the Todoist Inbox", error: "ECONNREFUSED" }]);
	await assert.rejects(saveLinks({ http: () => {}, env: { ...env, KARAKEEP_API_KEY: "" } }), /KARAKEEP_API_KEY is not set/);
});

test("a lasting failure is reported once a day, and again after it came back", () => {
	const seen = {}, f = [{ key: "1", step: "s", error: "e" }], hour = 3600e3;
	assert.equal(failuresToReport(f, seen, 1000).length, 1);
	assert.equal(failuresToReport(f, seen, 1000 + hour).length, 0);
	assert.equal(failuresToReport(f, seen, 1000 + 24 * hour).length, 1);
	assert.equal(failuresToReport([], seen, 1000 + 25 * hour).length, 0);
	assert.equal(failuresToReport(f, seen, 1000 + 26 * hour).length, 1);
});

test("the alert links the task and carries none of its text", () => {
	const msg = failureMessage([{ key: "1", step: "save to Karakeep", error: "HTTP 400" }, { key: "inbox", step: "read the Todoist Inbox", error: "HTTP 401" }]);
	assert.match(msg, /could not save to Karakeep: HTTP 400 https:\/\/app\.todoist\.com\/app\/task\/1\n/);
	assert.match(msg, /could not read the Todoist Inbox: HTTP 401$/);
});
