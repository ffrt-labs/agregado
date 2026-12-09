#!/usr/bin/env node
// Generates workflows/preferences-sync.json from src/ (agregado#191,
// ADR-0015). Rerun `npm run build` after editing src/ and commit the diff.
//
// Nightly: ask Agregado to regenerate PREFERENCES.md from the Reader's votes
// and Opens, and report what changed. The profile is edited in Agregado's PWA
// and kept only in its database (#252): no Google Doc, no Drive credential.
// Agregado still schedules nothing; this workflow is the schedule.
const path = require("node:path");
const { codeNode: codeNodeFor, link, writeWorkflow } = require("./lib/nodes");

const SRC = path.join(__dirname, "..", "src");
const OUT = path.join(__dirname, "..", "workflows", "preferences-sync.json");

const codeNode = (name, position, needs, body) => codeNodeFor(SRC, name, position, needs, body);

// 06:30, ahead of the 08:00 Digest (build-daily-digest.js), so the Articles
// enriched before the Digest are scored against tonight's profile. Same
// pinned timezone as the Digest.
const SYNC_CRON = "30 6 * * *";
const SYNC_TIMEZONE = "Europe/Berlin";

const secretHeader = { parameters: [{ name: "X-Enrichment-Secret", value: "={{ $env.ENRICHMENT_SECRET }}" }] };

const nodes = [
	{
		parameters: { rule: { interval: [{ field: "cronExpression", expression: SYNC_CRON }] } },
		id: "preferences-schedule",
		name: "Preferences schedule",
		type: "n8n-nodes-base.scheduleTrigger",
		typeVersion: 1.2,
		position: [0, 300],
	},
	codeNode("Build requests", [220, 300], ["preferences"], `
return [{ json: __mods.preferences.buildRequests($env) }];
`),
	{
		parameters: {
			method: "POST",
			url: "={{ $json.regenerateUrl }}",
			sendHeaders: true,
			headerParameters: secretHeader,
			options: {},
		},
		id: "regenerate",
		name: "Regenerate",
		type: "n8n-nodes-base.httpRequest",
		typeVersion: 4.2,
		position: [440, 300],
		onError: "continueErrorOutput",
	},
	// Ends the run quietly when nothing changed: no notification.
	codeNode("Describe change", [660, 200], ["preferences"], `
const result = $input.first().json;
if (!result.changed) return [];
return [{ json: { signals: result.signals, change: __mods.preferences.describeChange(result.previous, result.profile) } }];
`),
	{
		parameters: {
			method: "POST",
			// The same plain-text notification channel as the other workflows.
			url: "={{ $env.BRIDGE_ALERT_URL }}",
			sendBody: true,
			contentType: "raw",
			rawContentType: "text/plain",
			body: "=PREFERENCES updated from {{ $json.signals }} signals:\n{{ $json.change }}\nUndo by restoring an earlier version in Agregado's Settings.",
			options: {},
		},
		id: "notify-change",
		name: "Notify change",
		type: "n8n-nodes-base.httpRequest",
		typeVersion: 4.2,
		position: [880, 200],
	},
	codeNode("Describe failure", [660, 520], ["preferences"], `
return [{ json: { message: __mods.preferences.failureMessage($prevNode.name, $input.first().json) } }];
`),
	{
		parameters: {
			method: "POST",
			url: "={{ $env.BRIDGE_ALERT_URL }}",
			sendBody: true,
			contentType: "raw",
			rawContentType: "text/plain",
			body: "={{ $json.message }} Check n8n execution {{ $execution.id }}.",
			options: {},
		},
		id: "notify-failure",
		name: "Notify failure",
		type: "n8n-nodes-base.httpRequest",
		typeVersion: 4.2,
		position: [880, 520],
	},
	{
		parameters: { errorMessage: "preferences regeneration failed" },
		id: "fail",
		name: "Fail execution",
		type: "n8n-nodes-base.stopAndError",
		typeVersion: 1,
		position: [1100, 520],
	},
];
// Code nodes fail the execution loudly rather than routing a broken item on.
for (const n of nodes) if (n.type === "n8n-nodes-base.code") n.onError = "stopWorkflow";

const connections = {
	"Preferences schedule": { main: [[link("Build requests")]] },
	"Build requests": { main: [[link("Regenerate")]] },
	Regenerate: { main: [[link("Describe change")], [link("Describe failure")]] },
	"Describe change": { main: [[link("Notify change")]] },
	"Describe failure": { main: [[link("Notify failure")]] },
	"Notify failure": { main: [[link("Fail execution")]] },
};

const workflow = {
	name: "Preferences regeneration (nightly)",
	nodes,
	connections,
	active: false,
	settings: { executionOrder: "v1", timezone: SYNC_TIMEZONE },
	pinData: {},
	meta: { templateCredsSetupCompleted: false },
};

module.exports = { workflow };

if (require.main === module) writeWorkflow(workflow, OUT);
