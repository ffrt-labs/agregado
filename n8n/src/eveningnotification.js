// The Evening Set's notification and its reminder (agregado#313, ADR-0019), as
// Telegram messages. Agregado says whether one is due, and its text; this asks,
// sends, and says that it was sent.
//
// Agregado says yes once to each. A send that fails is not repeated: the
// channel may have taken it and lost the answer, and one missed notification is
// better than two. An evening whose send is not confirmed does not count as
// ignored.

// Longer than Agregado takes at most to build a set (a minute): giving up
// earlier could lose a yes.
const ASK_TIMEOUT_MS = 90_000;
const TIMEOUT_MS = 30_000;
const CONFIRM_TRIES = 3;
// A poll or two fail whenever Agregado restarts.
const FAILED_POLLS_TO_ALERT = 3;
const REMIND_AFTER_MS = 24 * 60 * 60 * 1000;

function config(env) {
	const get = (name) => {
		if (!env[name]) throw new Error(`${name} is not set`);
		return String(env[name]);
	};
	return {
		endpoint: `${get("AGREGADO_BASE_URL").replace(/\/+$/, "")}/api/private/evening/notification`,
		secret: get("ENRICHMENT_SECRET"),
		// The token is part of the address, so no error may repeat it.
		channel: `https://api.telegram.org/bot${get("TELEGRAM_BOT_TOKEN")}/sendMessage`,
		chat: get("TELEGRAM_READING_CHAT_ID"),
	};
}

// describeError never repeats a message or a body: they can name a private
// host.
function describeError(err) {
	const status = err && (err.httpCode || err.statusCode || err.status || (err.response && (err.response.status || err.response.statusCode)));
	return status ? `HTTP ${status}` : (err && err.code) || "no usable answer";
}

// poll does one run. It returns the evening it sent for, or "", and a message
// to alert with, or "". A send that failed throws, so that it shows in n8n.
// `state` is kept between runs and updated in place.
async function poll({ http, env, state, now }) {
	const cfg = config(env); // before asking, so that a yes can be sent
	const agregado = (url, timeout) => http({ method: "POST", url, headers: { "X-Enrichment-Secret": cfg.secret }, json: true, timeout });

	let answer;
	try {
		answer = await agregado(cfg.endpoint, ASK_TIMEOUT_MS);
		if (!answer || typeof answer.due !== "boolean") throw new Error("not Agregado's answer");
	} catch (err) {
		return { sent: "", message: failedPoll(state, describeError(err), now) };
	}
	delete state.failedPolls;
	delete state.alertedAt;
	// A no can have a reason, such as Karakeep being down. It is no failed poll,
	// so nobody is alerted: the page says it too, and the next poll asks again.
	if (!answer.due) return { sent: "", message: "" };

	// Plain text, so nothing in it is read as markup. The link is in the text,
	// and Telegram cannot reach it to make a preview.
	const body = { chat_id: cfg.chat, text: `${answer.title}\n${answer.text}`, link_preview_options: { is_disabled: true } };
	try {
		await http({ method: "POST", url: cfg.channel, body, json: true, timeout: TIMEOUT_MS });
	} catch (err) {
		throw new Error(`the notification for ${answer.evening} may not have arrived (${describeError(err)}); it is not sent again`);
	}

	for (let tries = 1; ; tries++) {
		try {
			await agregado(`${cfg.endpoint}/${answer.evening}/sent`, TIMEOUT_MS);
			return { sent: answer.evening, message: "" };
		} catch (err) {
			if (tries === CONFIRM_TRIES) throw new Error(`the notification for ${answer.evening} was sent, but Agregado could not record it (${describeError(err)})`);
		}
	}
}

// failedPoll counts polls that failed in a row and words the alert at the
// third, then once a day.
function failedPoll(state, error, now) {
	state.failedPolls = (state.failedPolls || 0) + 1;
	if (state.failedPolls < FAILED_POLLS_TO_ALERT || (state.alertedAt && now - state.alertedAt < REMIND_AFTER_MS)) return "";
	state.alertedAt = now;
	return `Agregado could not say whether the evening notification is due, ${state.failedPolls} times in a row: ${error}. It is asked again every 5 minutes.`;
}

module.exports = { poll };
