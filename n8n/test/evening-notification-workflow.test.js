const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { workflow } = require("../scripts/build-evening-notification");

const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const node = (name) => workflow.nodes.find((n) => n.name === name);
const env = { AGREGADO_BASE_URL: "http://agregado:8080/", ENRICHMENT_SECRET: "es", BRIDGE_ALERT_URL: "https://channel.example/topic" };
const yes = { due: true, evening: "2026-12-29", title: "Evening Set", text: "2 things to read are waiting.\nhttps://agregado.example/evening", link: "https://agregado.example/evening" };

// fake answers by what is asked: "ask", "send" or "sent". An answer that is a
// function runs, so it can throw as n8n's helper does.
function fake(answers) {
	const calls = [];
	const http = async (options) => {
		const what = options.url === env.BRIDGE_ALERT_URL ? "send" : options.url.endsWith("/sent") ? "sent" : "ask";
		calls.push({ what, ...options });
		const answer = answers[what];
		return typeof answer === "function" ? answer() : answer;
	};
	return { http, calls, count: (what) => calls.filter((c) => c.what === what).length };
}
const fails = (err) => () => { throw err; };

const run = async (http, state = {}, vars = env) => {
	const [item] = await new AsyncFunction("$env", "$getWorkflowStaticData", "require", node("Ask and send").parameters.jsCode)
		.call({ helpers: { httpRequest: http } }, vars, () => state, require);
	return item.json;
};

test("a yes is sent as plain text with its title and link, then confirmed", async () => {
	const f = fake({ ask: yes, sent: "" });
	assert.deepEqual(await run(f.http), { sent: "2026-12-29", message: "" });
	assert.deepEqual(f.calls.map((c) => c.what), ["ask", "send", "sent"]);
	const [ask, send, sent] = f.calls;
	assert.deepEqual([ask.method, ask.url, ask.headers["X-Enrichment-Secret"]], ["POST", "http://agregado:8080/api/private/evening/notification", "es"]);
	assert.deepEqual([send.method, send.body, send.headers], ["POST", yes.text, { "Content-Type": "text/plain; charset=utf-8", Title: "Evening Set", Click: yes.link }]);
	assert.deepEqual([sent.method, sent.url, sent.headers["X-Enrichment-Secret"]], ["POST", "http://agregado:8080/api/private/evening/notification/2026-12-29/sent", "es"]);
	// Agregado may take a minute to build the set. Giving up earlier could
	// lose a yes.
	assert.ok(ask.timeout > 60_000);
});

test("without a link there is no Click header", async () => {
	const { link, ...without } = yes;
	const f = fake({ ask: without });
	await run(f.http);
	assert.equal("Click" in f.calls[1].headers, false);
});

test("a no ends quietly", async () => {
	const f = fake({ ask: { due: false } });
	assert.deepEqual(await run(f.http), { sent: "", message: "" });
	assert.equal(f.calls.length, 1);
});

test("a send that fails is never repeated or confirmed, and fails the execution", async () => {
	for (const err of [{ httpCode: "502" }, { code: "ETIMEDOUT" }]) {
		const f = fake({ ask: yes, send: fails(err) });
		await assert.rejects(run(f.http), (e) => /2026-12-29/.test(e.message) && !e.message.includes("channel.example"));
		assert.deepEqual([f.count("send"), f.count("sent")], [1, 0]);
	}
});

test("only the confirmation is repeated, as that is safe", async () => {
	let left = 2;
	const flaky = fake({ ask: yes, sent: () => { if (left-- > 0) throw { code: "ECONNRESET" }; } });
	assert.equal((await run(flaky.http)).sent, "2026-12-29");
	assert.deepEqual([flaky.count("send"), flaky.count("sent")], [1, 3]);

	const down = fake({ ask: yes, sent: fails({ httpCode: 500 }) });
	await assert.rejects(run(down.http), /was sent.*HTTP 500/s);
	assert.equal(down.count("send"), 1);
});

test("failed polls are alerted at the third in a row, then daily, and a good one starts again", async (t) => {
	t.mock.timers.enable({ apis: ["Date"], now: Date.UTC(2026, 11, 29, 8) });
	const state = {}, down = fake({ ask: fails({ httpCode: "503", message: "secret host" }) }), up = fake({ ask: { due: false } });
	const alerts = async (polls, http = down.http) => {
		const out = [];
		for (let i = 1; i <= polls; i++) {
			const { message } = await run(http, state);
			if (message) out.push([i, message]);
			t.mock.timers.tick(5 * 60_000);
		}
		return out;
	};
	const day = 24 * 12;
	const first = await alerts(day);
	assert.equal(first.length, 1);
	assert.equal(first[0][0], 3);
	assert.match(first[0][1], /HTTP 503/);
	assert.doesNotMatch(first[0][1], /secret host/);
	assert.deepEqual((await alerts(day)).map(([i]) => i), [3]);
	await alerts(1, up.http);
	assert.deepEqual((await alerts(4)).map(([i]) => i), [3]);
	await alerts(1, up.http);
	assert.deepEqual(await alerts(2), []); // a restart
	assert.equal(down.count("send"), 0);
});

test("a no with a reason, such as Karakeep being down, is never alerted", async () => {
	const state = {}, f = fake({ ask: { due: false, reason: "the saved links cannot be reached" } });
	for (let i = 0; i < 12; i++) assert.deepEqual(await run(f.http, state), { sent: "", message: "" });
	assert.equal(f.count("send"), 0);
});

test("an answer that is not Agregado's counts as a failed poll", async () => {
	for (const answer of ["<html>", null, {}, { due: "yes" }]) {
		const state = {};
		for (let i = 0; i < 2; i++) await run(fake({ ask: answer }).http, state);
		assert.match((await run(fake({ ask: answer }).http, state)).message, /no usable answer/);
	}
});

test("a missing variable stops it before it asks, so no yes is lost", async () => {
	for (const name of Object.keys(env)) {
		const f = fake({ ask: yes });
		await assert.rejects(run(f.http, {}, { ...env, [name]: "" }), new RegExp(name));
		assert.equal(f.calls.length, 0);
	}
});

test("it polls every five minutes, is inactive, and has no inbound HTTP surface", () => {
	assert.equal(node("Evening notification schedule").parameters.rule.interval[0].expression, "*/5 * * * *");
	assert.equal(workflow.active, false);
	assert.equal(workflow.nodes.some((n) => n.type === "n8n-nodes-base.webhook"), false);
	assert.equal(node("Ask and send").retryOnFail, undefined);
});

test("every connection references existing nodes, and an alert fails the execution", () => {
	const names = new Set(workflow.nodes.map((n) => n.name));
	for (const [from, outputs] of Object.entries(workflow.connections)) {
		assert.ok(names.has(from), `unknown source ${from}`);
		for (const branch of outputs.main) for (const l of branch) assert.ok(names.has(l.node), `unknown target ${l.node}`);
	}
	assert.deepEqual(workflow.connections["Anything to report?"].main.map((b) => b.map((l) => l.node)), [["Notify failure"], []]);
	assert.equal(workflow.connections["Notify failure"].main[0][0].node, "Fail execution");
});

test("the committed workflow JSON is up to date with the generator", () => {
	const committed = fs.readFileSync(path.join(__dirname, "..", "workflows", "evening-notification.json"), "utf8");
	assert.equal(committed, JSON.stringify(workflow, null, 2) + "\n");
});
