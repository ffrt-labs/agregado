// Tells the app's own backend about errors nobody caught, in a page or a
// service worker (internal/weberrors; evidence/v1/README.md, "Web pages").
// It sends the error's type, the script's path and the function's name, and
// nothing else: never the message, the page's address or an ID. The backend
// takes none of it at its word.
//
// It must never do harm: it throws nothing, keeps nothing, and stops after
// ten reports a minute. An error the app expects and still has to pass on, it
// marks with `expected = true`; that one is not reported.
(function () {
	"use strict";
	var minute = 0, sent = 0;

	// A frame of a stack trace: "at name (url:1:2)" in Chrome, "name@url:1:2"
	// in Firefox and Safari. An anonymous function has no name; Firefox calls
	// one inside f "f/<".
	var chrome = /^\s+at (?:async )?(?:new )?(?:(.*?) (?:\[as [^\]]+\] )?\()?([a-z-]+:\/\/[^\s()]+?)(?::\d+)+\)?$/;
	var others = /^(?:.*\*)?([^@]*)@([a-z-]+:\/\/\S+?)(?::\d+)+$/;

	// The path of a script of this app. Anything else, above all the address
	// of a page with an inline script, is "".
	function path(address) {
		var url = new URL(address, location.href);
		return url.origin === location.origin && /^\/(?:static\/)?[\w-]+\.js$/.test(url.pathname) ? url.pathname : "";
	}

	// The innermost frame from this origin: [path, function name].
	function place(error, filename) {
		var stack = error && typeof error.stack === "string" ? error.stack : "";
		// The message comes first in Chrome, and may look like a frame.
		var message = String((error && error.message) || "");
		var at = message ? stack.indexOf(message) : -1;
		if (at >= 0 && /^[^\n@]*: $/.test(stack.slice(0, at))) stack = stack.slice(at + message.length);
		var lines = stack.slice(0, 20000).split("\n");
		for (var i = 0; i < lines.length; i++) {
			var frame = lines[i].length < 1000 && (chrome.exec(lines[i]) || others.exec(lines[i]));
			if (!frame || new URL(frame[2]).origin !== location.origin) continue;
			var name = (frame[1] || "").replace(/(\/?<)+$/, "").split("/").pop();
			return [path(frame[2]), /^[\w$]+(\.[\w$]+)*$/.test(name) ? name : ""];
		}
		// A script that doesn't parse has no frames.
		return [filename ? path(filename) : "", ""];
	}

	function type(error) {
		if (typeof DOMException === "function" && error instanceof DOMException) return "DOMException";
		return error instanceof Error && /^\w{1,40}$/.test(error.name) ? error.name : "";
	}

	// What was thrown can be anything, a getter that throws included.
	function read(what, otherwise) {
		try { return what(); } catch (_) { return otherwise; }
	}

	function report(error, filename) {
		try {
			if (read(function () { return error.expected === true; }, false)) return;
			var now = Math.floor(Date.now() / 60000);
			if (now !== minute) { minute = now; sent = 0; }
			if (++sent > 10) return;
			var where = read(function () { return place(error, filename); }, ["", ""]);
			var name = read(function () { return type(error); }, "");
			fetch("/evidence", {
				method: "POST",
				headers: { "Content-Type": "application/json" },
				body: JSON.stringify({ type: name, file: where[0], func: where[1] }),
				credentials: "omit",
				cache: "no-store",
				referrerPolicy: "no-referrer",
				keepalive: true,
			}).catch(function () {});
		} catch (_) {
			// Nothing to do about it, and nobody to tell.
		}
	}

	self.addEventListener("error", function (event) { report(event.error, event.filename); });
	self.addEventListener("unhandledrejection", function (event) { report(event.reason, ""); });
})();
