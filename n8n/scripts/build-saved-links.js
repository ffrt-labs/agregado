#!/usr/bin/env node
// Generates workflows/saved-links.json from src/savedlinks.js (agregado#308,
// ADR-0019). Rerun `npm run build` after editing src/ and commit the diff.
//
// Hourly: save the links in the Todoist Inbox to Karakeep and complete their
// tasks. One Code node does the calls, through n8n's own HTTP helper, because
// each task needs several calls whose order is the point: nothing in Todoist
// changes before Karakeep has confirmed the save.
const path = require("node:path");
const { codeNode: codeNodeFor, link, writeWorkflow } = require("./lib/nodes");

const SRC = path.join(__dirname, "..", "src");
const OUT = path.join(__dirname, "..", "workflows", "saved-links.json");

const codeNode = (name, position, body) => ({ ...codeNodeFor(SRC, name, position, ["savedlinks"], body), onError: "stopWorkflow" });

// Off the hour, and clear of the weekly triage of the same Inbox (06:17 UTC).
const CRON = "47 * * * *";

const nodes = [
	{
		parameters: { rule: { interval: [{ field: "cronExpression", expression: CRON }] } },
		id: "saved-links-schedule",
		name: "Saved links schedule",
		type: "n8n-nodes-base.scheduleTrigger",
		typeVersion: 1.2,
		position: [0, 300],
	},
	codeNode("Save links", [220, 300], `
const http = (options) => this.helpers.httpRequest({ json: true, timeout: 30000, ...options });
const report = await __mods.savedlinks.saveLinks({ http, env: $env });
const state = $getWorkflowStaticData("global");
state.reported = state.reported || {};
const due = __mods.savedlinks.failuresToReport(report.failures, state.reported, Date.now());
return [{ json: { ...report, failed: report.failures.length > 0, message: due.length ? __mods.savedlinks.failureMessage(due) : "" } }];
`),
	{
		parameters: {
			conditions: {
				options: { caseSensitive: true, leftValue: "", typeValidation: "strict", version: 2 },
				conditions: [{ id: "has-message", leftValue: "={{ $json.message }}", rightValue: "", operator: { type: "string", operation: "notEmpty", singleValue: true } }],
				combinator: "and",
			},
			options: {},
		},
		id: "anything-to-report",
		name: "Anything to report?",
		type: "n8n-nodes-base.if",
		typeVersion: 2.2,
		position: [440, 300],
	},
	{
		parameters: {
			method: "POST",
			// The same plain-text notification channel as the other workflows.
			url: "={{ $env.BRIDGE_ALERT_URL }}",
			sendBody: true,
			contentType: "raw",
			rawContentType: "text/plain",
			body: "={{ $json.message }}\nCheck n8n execution {{ $execution.id }}.",
			options: {},
		},
		id: "notify-failure",
		name: "Notify failure",
		type: "n8n-nodes-base.httpRequest",
		typeVersion: 4.2,
		position: [660, 200],
	},
	{
		parameters: { errorMessage: "saving links from Todoist failed" },
		id: "fail",
		name: "Fail execution",
		type: "n8n-nodes-base.stopAndError",
		typeVersion: 1,
		position: [880, 200],
	},
];

const connections = {
	"Saved links schedule": { main: [[link("Save links")]] },
	"Save links": { main: [[link("Anything to report?")]] },
	"Anything to report?": { main: [[link("Notify failure")], []] },
	"Notify failure": { main: [[link("Fail execution")]] },
};

const workflow = {
	name: "Saved links (Todoist to Karakeep, hourly)",
	nodes,
	connections,
	active: false,
	settings: { executionOrder: "v1", timezone: "Europe/Berlin" },
	pinData: {},
	meta: { templateCredsSetupCompleted: false },
};

module.exports = { workflow };

if (require.main === module) writeWorkflow(workflow, OUT);
