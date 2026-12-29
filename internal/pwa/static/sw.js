// Agregado's service worker (#252, ADR-0013): the current Edition, its Story
// pages with their Write-ups (#256) and the Article pages read offline.
//
// Pages are network-first, so online reading is always fresh and every visit
// reaches the server (an Article page visit records the Open). The Edition
// page asks the worker to pre-cache its Article pages; those requests carry
// the X-Agregado-Prefetch header, which the server never counts as an Open.
//
// Past Editions (#258): a visited /e/{date} page is kept like today's, and
// it pre-caches its own Story and Article pages, so it reads offline once
// visited. The list at /editions is kept too, and Coming Up (#289) as of its
// last visit. Search needs the server and is never cached. Bump CACHE whenever the templates change.
//
// The Evening Set (#311): /evening holds the whole set, so one visit keeps it.
// What the reader does with it goes through the outbox (outbox.js), which this
// worker sends: when a page asks, when the browser says the network is back, and
// before it asks for /evening, so that tonight's set knows what last night's was.
//
// Static files are network-first too: app.css and app.js change with each
// release, and serving them from the cache kept an installed app on the old
// ones until CACHE was bumped. The cache is only for offline.
importScripts("/static/outbox.js");

const CACHE = "agregado-v10";
const SHELL = ["/", "/static/app.css", "/static/app.js", "/static/outbox.js", "/manifest.webmanifest", "/static/icon-192.png"];
const PREFETCH_HEADER = "X-Agregado-Prefetch";

self.addEventListener("install", (event) => {
	event.waitUntil(
		caches.open(CACHE).then((cache) => cache.addAll(SHELL)).then(() => self.skipWaiting()).catch((error) => {
			// Agregado could not be reached. The install must fail, so that the
			// browser tries again later, but it is not an error to report.
			if (error instanceof TypeError) error.expected = true;
			throw error;
		}),
	);
});

self.addEventListener("activate", (event) => {
	event.waitUntil(
		caches.keys()
			.then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
			.then(() => self.clients.claim()),
	);
});

// Only Editions (today's and past), their Story pages, Article pages, the
// list of past Editions, Coming Up, the Evening Set and static files are cached. Search,
// Settings, votes, the private API and the legacy /r and /f links always go
// to the network.
function cacheable(url) {
	return url.pathname === "/" || url.pathname === "/editions" || url.pathname === "/coming-up" || url.pathname === "/evening" || url.pathname.startsWith("/articles/") || url.pathname.startsWith("/e/") ||
		url.pathname.startsWith("/static/") || url.pathname === "/manifest.webmanifest";
}

self.addEventListener("fetch", (event) => {
	const request = event.request;
	const url = new URL(request.url);
	if (request.method !== "GET" || url.origin !== self.location.origin || !cacheable(url)) return;

	const ready = url.pathname === "/evening" ? sendFirst() : Promise.resolve();
	event.respondWith(
		ready.then(() => fetchAndCache(request)).catch(() =>
			caches.match(request, { ignoreSearch: true }).then((hit) => hit || caches.match("/")),
		),
	);
});

// Sends the outbox, but holds the page up for three seconds at most.
function sendFirst() {
	return Promise.race([outbox.flush().catch(() => {}), new Promise((resolve) => setTimeout(resolve, 3000))]);
}

// Background Sync, where the browser has it: the reader need not come back.
self.addEventListener("sync", (event) => {
	if (event.tag !== "outbox") return;
	event.waitUntil(
		outbox.flush().then((empty) => {
			if (empty) return;
			// Rejecting asks the browser to try again; it is not a fault.
			const later = new Error("still offline");
			later.expected = true;
			throw later;
		}),
	);
});

async function fetchAndCache(request) {
	const response = await fetch(request);
	if (response.ok) {
		const cache = await caches.open(CACHE);
		await cache.put(request, response.clone());
	}
	return response;
}

// {type: "send"} from any page: the outbox has something, or may now get out.
// {type: "precache", urls: [...]} from the Edition page: its Article pages.
self.addEventListener("message", (event) => {
	const data = event.data || {};
	if (data.type === "send") event.waitUntil(outbox.flush().catch(() => {}));
	if (data.type !== "precache" || !Array.isArray(data.urls)) return;
	event.waitUntil(
		caches.open(CACHE).then((cache) =>
			Promise.all(
				data.urls.map((u) => {
					const url = new URL(u, self.location.origin);
					if (url.origin !== self.location.origin || !(url.pathname.startsWith("/articles/") || url.pathname.startsWith("/e/"))) return null;
					return fetch(url, { headers: { [PREFETCH_HEADER]: "1" } })
						.then((response) => (response.ok ? cache.put(url, response) : null))
						.catch(() => null);
				}),
			),
		),
	);
});
