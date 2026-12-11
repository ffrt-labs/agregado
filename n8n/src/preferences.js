// Pure helpers for the preferences-sync workflow (agregado#191, ADR-0015).
// PREFERENCES.md is edited in Agregado's PWA and lives only in Agregado's
// database; this workflow only asks Agregado to regenerate it from the
// Reader's votes and Opens each night, and reports a change. Nothing here
// talks to Google any more (#252). No I/O here, so it is unit-testable.

function buildRequests(env) {
	const baseUrl = env.AGREGADO_BASE_URL;
	if (!baseUrl) throw new Error("AGREGADO_BASE_URL is not set");
	const base = String(baseUrl).replace(/\/+$/, "");
	return {
		regenerateUrl: `${base}/api/private/preferences/regenerate`,
	};
}

// Mirrors preferences.Normalize in Go.
function normalize(text) {
	return String(text || "")
		.replace(/\r\n/g, "\n")
		.split("\n")
		.map((line) => line.replace(/[ \t]+$/, ""))
		.join("\n")
		.trim() + "\n";
}

// bulletsBySection maps each "## " section to its bullet texts.
function bulletsBySection(text) {
	const sections = {};
	let current = null;
	for (const line of normalize(text).split("\n")) {
		if (line.startsWith("## ")) {
			current = line.slice(3).trim();
			sections[current] = sections[current] || [];
		} else if (current && /^[-*] /.test(line)) {
			sections[current].push(line.slice(2).trim());
		}
	}
	return sections;
}

// describeChange lists the bullets the regeneration added and removed, so a
// bad rewrite is noticed from the notification alone. Capped to fit one
// notification; the PWA's version list has every full version.
function describeChange(before, after, maxChars = 900) {
	const a = bulletsBySection(before);
	const b = bulletsBySection(after);
	const lines = [];
	for (const section of new Set([...Object.keys(a), ...Object.keys(b)])) {
		const was = new Set(a[section] || []);
		const now = new Set(b[section] || []);
		for (const bullet of now) if (!was.has(bullet)) lines.push(`+ ${section}: ${bullet}`);
		for (const bullet of was) if (!now.has(bullet)) lines.push(`- ${section}: ${bullet}`);
	}
	if (lines.length === 0) return "wording changed only";
	let out = "";
	for (const [i, line] of lines.entries()) {
		if (out.length + line.length + 1 > maxChars) return `${out}… and ${lines.length - i} more`;
		out += (out ? "\n" : "") + line;
	}
	return out;
}

// failureMessage turns an HTTP node's error item into one line.
function failureMessage(step, item) {
	const err = (item && item.error) || item || {};
	const detail = err.description || err.message || (typeof err === "string" ? err : "") || "unknown error";
	return `Preferences regeneration failed at "${step}": ${detail}.`;
}

module.exports = { buildRequests, normalize, bulletsBySection, describeChange, failureMessage };
