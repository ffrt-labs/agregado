#!/usr/bin/env node
// Generates workflows/evening-notification.json from
// src/eveningnotification.js (agregado#313, ADR-0019). Rerun `npm run build`
// after editing src/ and commit the diff.
//
// Every five minutes: ask Agregado whether tonight's notification is due, and
// send it. The time is chosen in Agregado's Settings, so the schedule here only
// has to be frequent. One Code node does the calls, through n8n's own HTTP
// helper, because which of them can be repeated is the point.
const path = require("node:path");
const { codeNode: codeNodeFor, link, writeWorkflow } = require("./lib/nodes");

const SRC = path.join(__dirname, "..", "src");
const OUT = path.join(__dirname, "..", "workflows", "evening-notification.json");

const codeNode = (name, position, body) => ({ ...codeNodeFor(SRC, name, position, ["eveningnotification"], body), onError: "stopWorkflow" });

// All day: the time can be set to almost any hour.
const CRON = "*/5 * * * *";

const nodes = [
	{
		parameters: { rule: { interval: [{ field: "cronExpression", expression: CRON }] } },
		id: "evening-notification-schedule",
		name: "Evening notification schedule",
		type: "n8n-nodes-base.scheduleTrigger",
		typeVersion: 1.2,
		position: [0, 300],
	},
	codeNode("Ask and send", [220, 300], `
const http = (options) => this.helpers.httpRequest(options);
return [{ json: await __mods.eveningnotification.poll({ http, env: $env, state: $getWorkflowStaticData("global"), now: Date.now() }) }];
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
		parameters: { errorMessage: "asking Agregado about the evening notification failed" },
		id: "fail",
		name: "Fail execution",
		type: "n8n-nodes-base.stopAndError",
		typeVersion: 1,
		position: [880, 200],
	},
];

const connections = {
	"Evening notification schedule": { main: [[link("Ask and send")]] },
	"Ask and send": { main: [[link("Anything to report?")]] },
	"Anything to report?": { main: [[link("Notify failure")], []] },
	"Notify failure": { main: [[link("Fail execution")]] },
};

const workflow = {
	name: "Evening notification (every 5 minutes)",
	nodes,
	connections,
	active: false,
	// 288 runs a day, nearly all of which did nothing: only failed ones are kept.
	settings: { executionOrder: "v1", timezone: "Europe/Berlin", saveDataSuccessExecution: "none" },
	pinData: {},
	meta: { templateCredsSetupCompleted: false },
};

module.exports = { workflow };

if (require.main === module) writeWorkflow(workflow, OUT);
