// The outbox: what the reader did in the Evening Set, kept in the browser
// until Agregado has it, so an action made offline is not lost (#311). Pages
// and the service worker both load this file and share the one database; no
// build step, so it is a plain global.
//
// An entry is {url, body, at, sent}. The url is its key: the same action
// twice is one entry, and every url says which evening it is for, so sending
// it a day late still counts for that evening. An entry is sent once; should the
// answer get lost it is sent again, and the server takes repeats. Sent entries
// stay a while: a page read from the cache was made before them, and app.js uses
// them to skip what is done.
const outbox = (() => {
	const KEEP = 7 * 24 * 60 * 60 * 1000;

	const done = (request) =>
		new Promise((resolve, reject) => {
			request.onsuccess = () => resolve(request.result);
			request.onerror = () => reject(request.error);
		});

	let database;
	function open() {
		if (!database) {
			const request = indexedDB.open("agregado", 1);
			request.onupgradeneeded = () => request.result.createObjectStore("actions", { keyPath: "url" });
			database = done(request);
			database.catch(() => (database = undefined));
		}
		return database;
	}
	const store = async (mode) => (await open()).transaction("actions", mode).objectStore("actions");

	// Every entry, sent or not, the oldest first.
	async function all() {
		return (await done((await store("readonly")).getAll())).sort((a, b) => a.at - b.at);
	}

	// Keeps a POST to url, with body's fields if it has any. Call flush next.
	async function add(url, body = {}) {
		await done((await store("readwrite")).put({ url, body, at: Date.now(), sent: false }));
	}

	// Marks an entry sent, unless it was added again meanwhile.
	async function settle(entry) {
		const actions = await store("readwrite");
		const now = await done(actions.get(entry.url));
		if (now && now.at === entry.at) await done(actions.put({ ...now, sent: true }));
	}

	// Sends what is waiting, in order. Resolves to whether nothing is left;
	// being offline is not an error. Each call has its own turn: one that joined
	// a turn about to end would miss what was added just before.
	let last = Promise.resolve();
	function flush() {
		last = last.catch(() => {}).then(() => alone(send));
		return last;
	}
	// The worker sends, and a page only when it has no worker (app.js). Then
	// both can have reason to, so they take turns: the second finds the entries
	// already sent.
	const alone = (work) => (navigator.locks ? navigator.locks.request("outbox", work) : work());
	async function send() {
		for (const entry of await all()) {
			if (entry.sent && Date.now() - entry.at > KEEP) await done((await store("readwrite")).delete(entry.url));
		}
		let left = 0;
		// Read again after each one: a Takeaway can be written while the Done
		// before it is still on its way.
		const tried = new Set();
		const waiting = async () => (await all()).find((e) => !e.sent && !tried.has(e.url + " " + e.at));
		for (let entry; (entry = await waiting()); ) {
			tried.add(entry.url + " " + entry.at);
			let status;
			try {
				const response = await fetch(entry.url, {
					method: "POST",
					headers: { "X-Agregado-Action": "1" },
					body: new URLSearchParams(entry.body),
				});
				status = response.status;
			} catch {
				return false; // offline: the rest would fail too
			}
			// The server's trouble passes, so keep it. A refusal is for good:
			// kept, it would be sent for ever.
			if (status >= 500 || status === 408 || status === 429) left++;
			else await settle(entry);
		}
		return left === 0;
	}

	return { all, add, flush };
})();
