// Registers the service worker and, on the Edition page, asks it to
// pre-cache the Edition's Article pages for offline reading. No build step.
if ("serviceWorker" in navigator) {
	navigator.serviceWorker.register("/sw.js").catch(() => {});
	// An item shows in its tag tabs too: ask for each page once.
	const links = [...new Set(Array.from(document.querySelectorAll("a[data-article]")).map((a) => a.getAttribute("href")))];
	if (links.length > 0) {
		navigator.serviceWorker.ready.then((registration) => {
			if (registration.active) registration.active.postMessage({ type: "precache", urls: links });
		});
	}
}

// Marks where the reader is: the app bar's page and the open tag tab. The
// pages work without it; it only draws the underline.
(() => {
	const path = location.pathname;
	// A past Edition is under Past; a Story or Article page is under neither.
	const section = /^\/e\/\d{4}-\d{2}-\d{2}$/.test(path) ? "/editions" : path;
	for (const a of document.querySelectorAll("header.bar nav a")) {
		if (a.getAttribute("href") === section) a.setAttribute("aria-current", "page");
	}
	const tabs = document.querySelector("nav.tabs");
	if (!tabs) return;
	const mark = () => {
		const hash = location.hash.startsWith("#tag-") && document.querySelector(location.hash) ? location.hash : "#all";
		for (const a of tabs.querySelectorAll("a")) {
			const on = a.getAttribute("href") === hash;
			a.toggleAttribute("aria-current", on);
			if (on) {
				a.setAttribute("aria-current", "true");
				a.scrollIntoView({ block: "nearest", inline: "nearest" });
			}
		}
	};
	// A tab's section opens under the tabs, not above them.
	window.addEventListener("hashchange", () => {
		mark();
		if (location.hash === "#all" || location.hash.startsWith("#tag-")) tabs.scrollIntoView({ block: "start" });
	});
	mark();
})();
