const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { workflow } = require("../scripts/build-saved-links");

const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const node = (name) => workflow.nodes.find((n) => n.name === name);
const env = { TODOIST_API_TOKEN: "tt", TODOIST_INBOX_PROJECT_ID: "inbox", KARAKEEP_ADDRESS: "http://karakeep:3000", KARAKEEP_API_KEY: "kk" };

const runNode = (httpRequest, state = {}) =>
	new AsyncFunction("$env", "$getWorkflowStaticData", "require", node("Save links").parameters.jsCode)
		.call({ helpers: { httpRequest } }, env, () => state, require);

test("every connection references existing nodes", () => {
	const names = new Set(workflow.nodes.map((n) => n.name));
	for (const [from, outputs] of Object.entries(workflow.connections)) {
		assert.ok(names.has(from), `unknown source ${from}`);
		for (const branch of outputs.main) for (const l of branch) assert.ok(names.has(l.node), `unknown target ${l.node}`);
	}
});

test("it runs hourly with no inbound HTTP surface and never calls Agregado", () => {
	assert.equal(node("Saved links schedule").parameters.rule.interval[0].expression, "47 * * * *");
	assert.equal(workflow.nodes.some((n) => n.type === "n8n-nodes-base.webhook"), false);
	assert.doesNotMatch(JSON.stringify(workflow), /AGREGADO_BASE_URL|ENRICHMENT_SECRET/);
});

test("an empty Inbox ends quietly", async () => {
	const [out] = await runNode(async () => ({ results: [], next_cursor: null }));
	assert.deepEqual(out.json, { saved: [], secrets: 0, failures: [], failed: false, message: "" });
});

test("a failure is worded for the alert once, then remembered", async () => {
	const state = {}, down = async () => { throw { httpCode: "401" }; };
	assert.match((await runNode(down, state))[0].json.message, /read the Todoist Inbox: HTTP 401/);
	const [again] = await runNode(down, state);
	assert.deepEqual([again.json.failed, again.json.message], [true, ""]);
});

test("only a message reaches the alert, and the alert fails the execution", () => {
	assert.deepEqual(workflow.connections["Anything to report?"].main.map((b) => b.map((l) => l.node)), [["Notify failure"], []]);
	assert.equal(workflow.connections["Notify failure"].main[0][0].node, "Fail execution");
});

test("the committed workflow JSON is up to date with the generator", () => {
	const committed = fs.readFileSync(path.join(__dirname, "..", "workflows", "saved-links.json"), "utf8");
	assert.equal(committed, JSON.stringify(workflow, null, 2) + "\n");
});
