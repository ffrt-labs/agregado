const test = require("node:test");
const assert = require("node:assert/strict");
const { buildRequests, normalize, describeChange, failureMessage } = require("../src/preferences");

const env = { AGREGADO_BASE_URL: "https://agregado.example/" };

test("buildRequests targets only Agregado's regenerate endpoint", () => {
	assert.deepEqual(buildRequests(env), {
		regenerateUrl: "https://agregado.example/api/private/preferences/regenerate",
	});
});

test("buildRequests no longer needs a Google Doc", () => {
	assert.doesNotThrow(() => buildRequests({ AGREGADO_BASE_URL: "https://agregado.example" }));
});

test("buildRequests fails loudly on missing configuration", () => {
	assert.throws(() => buildRequests({ AGREGADO_BASE_URL: undefined }), /AGREGADO_BASE_URL/);
});

test("normalize matches Go's: CRLF and trailing spaces on list items go", () => {
	assert.equal(normalize("# PREFERENCES\r\n\r\n- a  \r\n- b\t\n\n"), "# PREFERENCES\n\n- a\n- b\n");
});

const before = "# PREFERENCES\n\n## Topics I want\n\n- Go  \n- (example: x)\n\n## Topics I skip\n\n- crypto\n";

test("describeChange lists added and removed bullets per section", () => {
	const after = "# PREFERENCES\n\n## Topics I want\n\n- Go\n- Homelab networking\n\n## Topics I skip\n\n- crypto\n";
	assert.equal(describeChange(before, after), "+ Topics I want: Homelab networking\n- Topics I want: (example: x)");
});

test("describeChange says so when only wording outside the bullets changed", () => {
	assert.equal(describeChange(before, before.replace("# PREFERENCES\n", "# PREFERENCES\n\nIntro.\n")), "wording changed only");
});

test("describeChange stays within one notification", () => {
	const many = "# PREFERENCES\n\n## Topics I want\n\n" + Array.from({ length: 100 }, (_, i) => `- topic number ${i}`).join("\n");
	const out = describeChange("# PREFERENCES\n", many, 200);
	assert.ok(out.length < 230, out);
	assert.match(out, /… and \d+ more$/);
});

test("failureMessage names the failed step and the error", () => {
	const msg = failureMessage("Regenerate", { error: { message: "502 - regeneration failed" } });
	assert.match(msg, /Regenerate/);
	assert.match(msg, /502 - regeneration failed/);
	assert.doesNotMatch(msg, /Doc/);
});
