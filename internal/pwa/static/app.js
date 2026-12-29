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
	const tabs = document.querySelector("nav.tabs:not(.settings-tabs)");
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

// Settings: tabs switch in place, and forms marked data-async save without
// leaving the page. Without script the tabs are links and forms post and
// redirect back, so this only spares the reload.
(() => {
	const nav = document.querySelector("nav.settings-tabs");
	if (!nav) return;
	const notice = document.querySelector("main > p.notice[role=status]");
	const say = (text, bad) => {
		notice.textContent = text;
		notice.classList.toggle("bad", !!bad);
		notice.hidden = !text;
	};
	const open = (name) => {
		for (const a of nav.querySelectorAll("a[data-tab]")) {
			if (a.dataset.tab === name) a.setAttribute("aria-current", "true");
			else a.removeAttribute("aria-current");
		}
		for (const p of document.querySelectorAll("section.panel")) p.hidden = p.dataset.tab !== name;
		history.replaceState(null, "", "/settings?tab=" + name);
	};
	nav.addEventListener("click", (e) => {
		const a = e.target.closest("a[data-tab]");
		if (!a || e.metaKey || e.ctrlKey || e.shiftKey) return;
		e.preventDefault();
		say("");
		open(a.dataset.tab);
	});

	// The row scrolls, and a link can open a tab at its end.
	nav.querySelector("[aria-current]")?.scrollIntoView({ block: "nearest", inline: "nearest" });

	// Sources: count unsaved changes, and check or uncheck every row at once.
	const wire = (panel) => {
		const form = panel.querySelector("form.sources");
		if (!form) return;
		const dirty = form.querySelector("[data-dirty]");
		const count = () => {
			const n = [...form.querySelectorAll("select[data-was]")].filter((s) => s.value !== "" && s.value !== s.dataset.was).length;
			dirty.textContent = n === 0 ? "" : n === 1 ? "1 unsaved change" : n + " unsaved changes";
		};
		form.addEventListener("change", (e) => {
			if (e.target.matches("[data-pick-all]")) {
				for (const c of form.querySelectorAll("input[name=pick]")) c.checked = e.target.checked;
			}
			count();
		});
	};
	document.querySelectorAll("section.panel").forEach(wire);

	document.addEventListener("submit", async (e) => {
		const form = e.target;
		if (!form.matches("section.panel form[data-async]")) return;
		e.preventDefault();
		const panel = form.closest("section.panel");
		// Read the form before disabling its buttons: a disabled submitter is
		// left out, and Apply is told from Save by its button.
		const body = new URLSearchParams(new FormData(form, e.submitter));
		const buttons = form.querySelectorAll("button");
		buttons.forEach((b) => (b.disabled = true));
		try {
			let ok, text;
			try {
				const res = await fetch(form.action, { method: "POST", body, credentials: "same-origin" });
				ok = res.ok;
				text = await res.text();
			} catch {
				say("Not saved: Agregado could not be reached.", true);
				return;
			}
			if (!ok) {
				say("Not saved: " + text.trim(), true);
				return;
			}
			const page = new DOMParser().parseFromString(text, "text/html");
			const fresh = page.querySelector('section.panel[data-tab="' + panel.dataset.tab + '"]');
			if (fresh) {
				fresh.hidden = false;
				panel.replaceWith(fresh);
				wire(fresh);
			}
			const done = page.querySelector("main > p.notice[role=status]");
			say(done ? done.textContent : "Saved.");
		} finally {
			buttons.forEach((b) => (b.disabled = false));
		}
	});
})();

// The Evening Set: one item at a time. An action goes into the outbox and the
// next item shows at once, online or not; without script the forms post and
// the server shows the next.
(() => {
	// The worker sends if there is one: a page the reader leaves while an answer
	// is on its way never marks the entry sent, and the next page repeats it.
	const send = () => {
		const worker = navigator.serviceWorker?.controller;
		if (worker) worker.postMessage({ type: "send" });
		else outbox.flush().catch(() => {});
	};
	window.addEventListener("online", send);
	// The worker before this one may not have known the message.
	navigator.serviceWorker?.addEventListener("controllerchange", send);
	document.addEventListener("visibilitychange", () => {
		if (document.visibilityState === "visible") send();
	});

	const set = document.querySelector("[data-evening]");
	if (!set) {
		send();
		return;
	}
	const items = [...set.querySelectorAll("[data-item]")];
	const questions = [...set.querySelectorAll("[data-takeaway]")];
	const end = set.querySelector("[data-end]");
	const path = (item, action) => "/evening/" + set.dataset.evening + "/" + item.dataset.item + "/" + action;
	const finished = new Set();

	const show = (part) => {
		for (const other of [...items, ...questions, end]) other.hidden = other !== part;
	};
	// Shows part in place of what the reader just acted on.
	const moveTo = (part) => {
		show(part);
		window.scrollTo(0, 0);
		part.querySelector("h1").focus({ preventScroll: true });
		// The buttons are where the last item's were, so the second tap of a
		// double tap would answer this one unread.
		const buttons = part.querySelectorAll(".evening-actions button, .takeaway button, .takeaway .button");
		buttons.forEach((b) => (b.inert = true));
		setTimeout(() => buttons.forEach((b) => (b.inert = false)), 400);
	};
	// The first item not finished with, or the end.
	const next = () => items.find((i) => !finished.has(i)) || end;
	// After Done, an item that matched a Goal asks what the reader will use.
	const finish = (item, done) => {
		finished.add(item);
		moveTo((done && questions.find((q) => q.dataset.takeaway === item.dataset.item)) || next());
	};
	const keep = async (url, body) => {
		await outbox.add(url, body);
		send();
		const registration = await navigator.serviceWorker?.getRegistration();
		await registration?.sync?.register("outbox").catch(() => {}); // not in every browser
	};

	set.addEventListener("submit", (e) => {
		const form = e.target;
		const url = form.getAttribute("action");
		const item = form.closest("[data-item]");
		if (item) {
			e.preventDefault();
			// Where the browser keeps nothing, post the plain way.
			keep(url).then(
				() => finish(item, url.endsWith("/done")),
				() => form.submit(),
			);
		} else if (form.closest("[data-takeaway]")) {
			e.preventDefault();
			const text = form.elements.text.value.trim();
			if (!text) moveTo(next());
			else keep(url, { text }).then(() => moveTo(next()), () => form.submit());
		}
	});
	set.addEventListener("click", (e) => {
		if (e.target.closest("[data-no-takeaway]")) {
			e.preventDefault();
			moveTo(next());
			return;
		}
		const link = e.target.closest("a[data-original]");
		if (link) keep(path(link.closest("[data-item]"), "open")).catch(() => {});
	});

	// A page from the cache is older than what was done on it since.
	outbox.all().then((entries) => {
		const urls = new Set(entries.map((e) => e.url));
		for (const item of items) {
			if (urls.has(path(item, "done")) || urls.has(path(item, "skip"))) finished.add(item);
		}
		show(next());
		send();
	}).catch(() => {});
})();
