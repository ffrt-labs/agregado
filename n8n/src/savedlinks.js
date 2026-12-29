// The saved-links workflow (agregado#308, ADR-0019): links in the Todoist
// Inbox become Bookmarks in Karakeep, then the task is completed. The caller
// passes `http`, so everything here runs in a unit test without a network.
//
// The rules are the read-later route of felipeafreitas/backlog's TRIAGE.md.
// Anything they do not clearly cover stays in the Inbox, untouched.

const TODOIST = "https://api.todoist.com/api/v1";
const SAVED = "Saved to read later: Karakeep bookmark";
const REMIND_AFTER_MS = 24 * 60 * 60 * 1000;

const MARKDOWN_LINK = /\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)/;
const LINK = /\[([^\]]*)\]\((https?:\/\/[^\s)]+)\)|https?:\/\/[^\s<>]+/g;
const MAPS = /^https?:\/\/(maps\.app\.goo\.gl|goo\.gl\/maps|(www\.)?google\.[a-z.]+\/maps|maps\.google\.|maps\.apple\.com|(www\.)?openstreetmap\.org)/i;

function findLinks(text) {
	return [...String(text || "").matchAll(LINK)].map((m) => {
		const md = MARKDOWN_LINK.exec(m[0]);
		if (md) return { raw: m[0], url: md[2], title: md[1].trim() };
		// A bare URL at the end of a sentence does not own its punctuation.
		const url = m[0].replace(/[.,;:!?'")\]]+$/, "");
		return { raw: url, url, title: "" };
	});
}

const hasWords = (text) => /[\p{L}\p{N}]/u.test(text);
const tidy = (text) => String(text || "").replace(/[ \t]+/g, " ").trim();

// pickLink says which link a task saves, or null when the task is not one to
// save. `words` is what the task says besides the link: why it was saved.
function pickLink(task) {
	if (task.parent_id || (task.due && task.due.is_recurring)) return null;
	const labels = (task.labels || []).map((l) => String(l).toLowerCase());
	const content = String(task.content || "");
	const inContent = findLinks(content);
	const without = (text, link) => tidy(text.replace(link.raw, " "));

	if (labels.includes("read")) {
		if (inContent.length > 1) return null; // which one is for a person to say
		if (inContent.length === 1) return { ...inContent[0], words: without(content, inContent[0]), from: "content" };
		const [link] = findLinks(task.description);
		return link ? { ...link, words: tidy(content), from: "description" } : null;
	}
	if (labels.length > 0 || inContent.length !== 1) return null;
	const words = without(content, inContent[0]);
	if (hasWords(words) || MAPS.test(inContent[0].url)) return null;
	return { ...inContent[0], words: "", from: "content" };
}

const SECRET_WORD = "pass(?:word|code|phrase)|passwort|senha|token|api[ _-]?key|client[ _-]?(?:id|secret)|secret|voucher|gutschein(?:code)?|gift ?(?:card|code)|pin|tan|iban|recovery code|código";
const LABELLED = new RegExp(`(?<![\\p{L}\\p{N}])(?:${SECRET_WORD})\\s*[:=]\\s*\\S{3,}`, "iu");
// A page title may well say "Token: what it is", so there the value needs a digit.
const LABELLED_IN_TITLE = new RegExp(`(?<![\\p{L}\\p{N}])(?:${SECRET_WORD})\\s*[:=]\\s*(?=\\S*\\d)\\S{4,}`, "iu");
const IBAN = /\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){3,7}(?: ?[A-Z0-9]{1,4})?\b/;
const CARD = /\b\d(?:[ -]?\d){12,18}\b/;
const RANDOM = /(?=[\w+/=-]*\d)(?=[\w+/=-]*[A-Za-z])[\w+/=-]{20,}/;

// looksSecret errs towards leaving a task alone: nothing it flags is copied.
function looksSecret(texts) {
	return texts.some((text) => {
		const links = findLinks(text);
		if (links.some((l) => /^https?:\/\/[^/?#]*@/.test(l.url))) return true; // user:password@host
		if (links.some((l) => LABELLED_IN_TITLE.test(l.title))) return true;
		const rest = links.reduce((t, l) => t.replace(l.raw, " "), String(text || ""));
		return [LABELLED, IBAN, CARD, RANDOM].some((re) => re.test(rest));
	});
}

const marker = (task) => `todoist:${task.id}`;
const hasMarker = (note, task) => String(note || "").split(/\s+/).includes(marker(task));

// buildNote keeps everything the task said besides the link, verbatim, then
// the marker that makes a second run recognise its own work.
function buildNote(task, link, subtasks, comments) {
	const description = link.from === "description"
		? tidy(String(task.description).replace(link.raw, " "))
		: String(task.description || "").trim();
	const list = [...subtasks.map((s) => `- ${s.content}`), ...comments.map((c) => `- Comment: ${c}`)].join("\n");
	const markers = [marker(task)];
	if (subtasks.length) markers.push(`todoist-subtasks:${subtasks.map((s) => s.id).join(",")}`);
	return [hasWords(link.words) ? link.words : "", description, list, markers.join("\n")].filter(Boolean).join("\n\n");
}

function config(env) {
	const get = (name) => {
		if (!env[name]) throw new Error(`${name} is not set`);
		return String(env[name]);
	};
	return {
		todoistToken: get("TODOIST_API_TOKEN"),
		inbox: get("TODOIST_INBOX_PROJECT_ID"),
		karakeep: `${get("KARAKEEP_ADDRESS").replace(/\/+$/, "")}/api/v1`,
		karakeepKey: get("KARAKEEP_API_KEY"),
	};
}

// describeError never repeats a response body: it can echo the task's text.
function describeError(err) {
	const status = err && (err.httpCode || err.statusCode || err.status || (err.response && (err.response.status || err.response.statusCode)));
	return status ? `HTTP ${status}` : (err && err.code) || (err && err.expected && err.message) || "no usable answer";
}

const expected = (message) => Object.assign(new Error(message), { expected: true });

// saveLinks does one run. It returns what it saved and what failed, by task
// id, and never the text of a task. One failing task does not stop the rest.
async function saveLinks({ http, env }) {
	const cfg = config(env);
	const todoist = (method, path, extra) => http({ method, url: TODOIST + path, headers: { Authorization: `Bearer ${cfg.todoistToken}` }, ...extra });
	const karakeep = (method, path, extra) => http({ method, url: cfg.karakeep + path, headers: { Authorization: `Bearer ${cfg.karakeepKey}` }, ...extra });
	const all = async (path, qs) => {
		const out = [];
		let cursor;
		do {
			const page = await todoist("GET", path, { qs: { ...qs, limit: 200, ...(cursor ? { cursor } : {}) } });
			if (!page || !Array.isArray(page.results)) throw expected("Todoist answered without a result list");
			out.push(...page.results);
			cursor = page.next_cursor;
		} while (cursor);
		return out;
	};

	const report = { saved: [], secrets: 0, failures: [] };
	let tasks;
	try {
		tasks = await all("/tasks", { project_id: cfg.inbox });
	} catch (err) {
		report.failures.push({ key: "inbox", step: "read the Todoist Inbox", error: describeError(err) });
		return report;
	}
	const below = (id) => tasks.filter((t) => t.parent_id === id).flatMap((t) => [t, ...below(t.id)]);

	for (const task of tasks) {
		const link = pickLink(task);
		if (!link) continue;
		let step = "read the comments";
		try {
			const subtasks = below(task.id);
			const comments = (await all("/comments", { task_id: task.id })).map((c) => String(c.content || ""));
			const own = comments.filter((c) => !c.startsWith(SAVED));
			if (looksSecret([task.content, task.description, ...subtasks.flatMap((s) => [s.content, s.description]), ...own])) {
				report.secrets++;
				continue;
			}

			step = "save to Karakeep";
			const note = buildNote(task, link, subtasks, own.filter(Boolean));
			const known = await karakeep("GET", "/bookmarks/check-url", { qs: { url: link.url } });
			let bookmark = known && known.bookmarkId
				? await karakeep("GET", `/bookmarks/${known.bookmarkId}`)
				: await karakeep("POST", "/bookmarks", { body: { type: "link", url: link.url, note, source: "api", ...(link.title ? { title: link.title } : {}) } });
			if (!bookmark || !bookmark.id) throw expected("Karakeep answered without a bookmark");
			// Already bookmarked, now or in a race with the check: saved again. Its
			// note is kept, and one already read is un-archived so that it comes
			// back in the Evening Set. Agregado tells a new save by the new marker
			// (internal/eveningset/rules.go).
			if (!hasMarker(bookmark.note, task)) {
				await karakeep("PATCH", `/bookmarks/${bookmark.id}`, { body: { note: [bookmark.note, note].filter(Boolean).join("\n\n"), archived: false } });
				bookmark = await karakeep("GET", `/bookmarks/${bookmark.id}`);
				if (!hasMarker(bookmark && bookmark.note, task)) throw expected("Karakeep did not keep the note");
				if (bookmark.archived) throw expected("Karakeep did not un-archive the bookmark");
			}

			// Only now is the save confirmed, so only now does the task change.
			step = "complete the task (the link is saved)";
			if (!comments.some((c) => c.startsWith(SAVED) && c.includes(bookmark.id))) {
				await todoist("POST", "/comments", { body: { task_id: task.id, content: `${SAVED} ${bookmark.id}` } });
			}
			await todoist("POST", `/tasks/${task.id}/close`);
			report.saved.push({ task: task.id, bookmark: bookmark.id });
		} catch (err) {
			report.failures.push({ key: String(task.id), step, error: describeError(err) });
		}
	}
	return report;
}

// failuresToReport keeps an hourly job from alerting every hour: a failure is
// reported when it is new, and again each day it lasts. `seen` maps a
// failure's key to when it was last reported, and is updated in place.
function failuresToReport(failures, seen, now) {
	const current = new Set(failures.map((f) => f.key));
	for (const key of Object.keys(seen)) if (!current.has(key)) delete seen[key];
	const due = failures.filter((f) => !seen[f.key] || now - seen[f.key] >= REMIND_AFTER_MS);
	for (const f of due) seen[f.key] = now;
	return due;
}

function failureMessage(failures) {
	const lines = failures.slice(0, 5).map((f) => {
		const where = f.key === "inbox" ? "" : ` https://app.todoist.com/app/task/${f.key}`;
		return `- could not ${f.step}: ${f.error}${where}`;
	});
	if (failures.length > 5) lines.push(`- and ${failures.length - 5} more`);
	return `Saving links from Todoist failed. The tasks are still open and are retried every hour.\n${lines.join("\n")}`;
}

module.exports = { findLinks, pickLink, looksSecret, buildNote, saveLinks, failuresToReport, failureMessage, SAVED };
