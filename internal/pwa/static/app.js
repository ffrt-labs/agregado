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
