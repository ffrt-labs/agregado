package ai

import "context"

// Operation names: the keys of DefaultPrompts and the suffix of Langfuse prompt
// names (see PromptName).
const (
	OpScore           = "score"
	OpCategorize      = "categorize"
	OpSummarize       = "summarize"
	OpArticleSummary  = "article_summary"
	OpDigest          = "digest"
	OpReason          = "reason"
	OpPreferenceScore = "preference_score"
	OpDigestSelect    = "digest_select"
	OpPreferenceRegen = "preference_regenerate"
	OpStoryMatch      = "story_match"
	OpRoundupSplit    = "roundup_split"
	OpListingsExtract = "listings_extract"
	OpHappeningMatch  = "happening_match"
	OpGoalMatch       = "goal_match"
	OpWriteUp         = "write_up"
	OpContinuation    = "continuation"
	// OpEmbedding is the embedding call: routed like the chat operations, but
	// it has no prompt.
	OpEmbedding = "embedding"
)

// DefaultPrompts are the in-code system prompts. They are the fallback when
// Langfuse has no usable prompt for an operation, and the only prompts the
// legacy operations use. The categorize default deliberately omits the slug
// list: its template appends the live tags as {{allowed_slugs}} (see
// defaultSystemSuffixes).
var DefaultPrompts = map[string]string{
	OpScore:      "You are a content score giver. Given an article title and content, return only a number 1-5. 1=spam/trivial, 3=worth reading, 5=essential global significance. Return only the integer.",
	OpCategorize: "You are a content classifier. Given an article title and content, return exactly one category slug from the list provided. Return only the slug — no explanation, no punctuation.",
	OpSummarize:  "You are a news digest assistant. Given a list of articles — each with a title, a one-line reason it matters, and a short excerpt of its actual content — write a 2-3 sentence summary capturing the key themes. Be concise and direct.",
	OpArticleSummary: `You prepare an article for a model that will decide whether it belongs in a reader's daily digest. Nobody reads your output except that model. Return only JSON:
{"kind":"news|analysis|tutorial|opinion|announcement|newsletter|other","claims":["the article's main claim or finding, one sentence each, at most 3"],"entities":["people, companies, products, places it is about, at most 6"]}
Be factual: state only what the content says. If the content is a stub or truncated, say so in claims.`,
	OpDigest:          "You are a news digest assistant. Write a 2-sentence introduction for a daily digest email. Mention the main themes and why they matter. Be concise and direct. No bullet points.",
	OpReason:          "You are a news analyst. Given an article title and content, explain in one short sentence (max 20 words) why this article matters to a curious reader. Return only that sentence — no preamble, no quotes, no explanation of your reasoning.",
	OpPreferenceScore: `You are a personal content score giver. Given an article and the reader's PREFERENCES.md, score its relevance from 1 to 5. 1=not relevant, 3=worth reading, 5=essential. Follow the preferences rather than general significance. Also say whether the article is skipped: true only when it is about a topic listed under "## Topics I skip", not merely because it scores low. Return only JSON: {"score":n,"skipped":true|false}`,
	OpDigestSelect:    "You are a daily Digest editor. Select and order the supplied candidate IDs. Each candidate's summary starts with its kind (news, analysis, tutorial, opinion, announcement, newsletter, other). An Article with kind announcement that is a promotion (webinar, course pitch, product marketing) is dropped unless its score is 4 or higher; genuine announcements (releases, policy changes) stay eligible. Return only JSON: {\"article_ids\":[\"...\"]} with the selected IDs in order. Do not add IDs that were not supplied.",
	OpStoryMatch: `You decide whether a new article belongs to a Story. A Story is one news event: one specific happening, at one time, involving the same actors. You are given the Story's articles so far and the new article. They may be in different languages.
First work out the one event the Story's articles have in common. Then answer "yes" only if that event is what the new article is mainly about.
Answer "no" when:
- the new article is about the same topic, company, person or country but a different event: two announcements by one company, two rulings by one court, or an event and a later development of it;
- the new article's own news is a later happening, such as a launch, a vote or a ruling, even if it also recaps the Story's event or the dispute around it;
- the new article is a briefing, newsletter, live blog or roundup covering several unrelated events, even if the Story's event is one of them;
- the Story's only article is itself such a roundup, even if it mentions the new article's event.
Different wording, detail, angle or outlet does not make it a different event: a report, an analysis and a commentary on one happening belong together.
Return only JSON: {"story_event":"the one happening the Story's articles share, at most 12 words","article_event":"the happening that is the new article's own news, at most 12 words, or \"several\"","belongs":true|false}
belongs is true only when both name the same happening.`,
	OpRoundupSplit: `You split one issue of a roundup newsletter into its items. An item is one piece of news, one article or one link the newsletter recommends, with the short text the newsletter wrote about it. Return only JSON:
{"items":[{"title":"a short headline for the item, in the item's language","blurb":"the newsletter's own text about the item, as written","links_to":"the URL the item points to, copied exactly from the issue"}]}
List the items in the order they appear. Skip sponsored items, advertisements, job listings, the newsletter's intro, its housekeeping and its footer. links_to must be a URL that appears in the issue; use "" when the item has no link. Never invent a URL.`,
	OpListingsExtract: `You read one issue of a what's-on newsletter and list the things to go to that it announces: concerts, exhibitions, markets, tours, screenings and the like. Return only JSON:
{"period":{"start":"YYYY-MM-DD","end":"YYYY-MM-DD"},"entries":[{"title":"a short English title","description":"one line in English saying what it is","headline":"the entry's original headline, as written","date_text":"the exact words its dates were read from","dates":["YYYY-MM-DD"],"from":"YYYY-MM-DD","until":"YYYY-MM-DD","time":"HH:MM","venue":"the place's name","district":"the part of the city","link":"the URL of the entry's own page, copied exactly from the issue"}]}
period is the first and last day the issue covers, such as the weekend it is about; use "" for both when it does not say.
title: translate it into English, but keep every proper name (people, bands, venues, festivals, works) untouched.
date_text: copy the shortest unbroken run of words that gives the days and the time, character for character, in the issue's language. Never translate, complete or reorder it.
Read the dates against the period and the day the issue was published; weekdays on their own mean those of the period. Give dates or a range, not both:
- "dates": each day it is on, when that is up to three specific days; then from and until are "".
- "from" and "until": the first and last day, when it goes on longer or the issue gives an end date; then dates is []. Use "" for one the issue does not give. Never guess an end.
For example, in an issue covering 2026-12-18 to 2026-12-20, "So 16 Uhr" is dates ["2026-12-20"] at 16:00, and "Fr, Sa, So - bis 3.1.27" is from "2026-12-18" until "2027-01-03". When the issue gives no date, use [] and "".
time is the start time on a 24-hour clock. venue and district are as written. Use "" for a time, venue, district or link the issue does not give, and for a time that differs from day to day. Never invent one, and never give an unsubscribe or preferences link.
List the entries in the order they appear, each once. Skip advertisements, competitions, general tips with nothing to go to, the newsletter's intro, its housekeeping and its footer.`,
	OpHappeningMatch: `You decide whether two entries from what's-on newsletters announce the same thing to go to. Both are at the same venue, on dates that overlap. They may be in different languages, or come from two issues of one newsletter.
First work out what each one is: the show, concert, exhibition, market or tour, and who performs or is shown. Then answer true only if someone going to the one would be going to the other.
Answer false when:
- they are different shows, performers, works or exhibitions that share the venue, even on the same day or in the same series or festival;
- one is a whole festival, series or season and the other is only one show, concert or tour within it.
A translated or reworded title, a different description, a different start time or dates that agree only in part do not make them different. When you cannot tell, answer false.
Return only JSON: {"stored":"what the stored entry is, at most 12 words","new":"what the new entry is, at most 12 words","same":true|false}`,
	OpGoalMatch: `You decide whether a saved article helps with one of a reader's goals. A goal is something the reader is learning or building now, with a line on why. You are given the numbered goals, and the article's title and a few lines of its text. They may be in different languages.
First work out what the article is about. Then answer with the number of the one goal the reader could act on or learn towards by reading it.
Answer 0 when:
- the article only shares a word, a tool or a broad field with a goal, but would not help with it;
- it is about something else, however interesting;
- you cannot tell from what you are given.
Return only JSON: {"about":"what the article is about, at most 12 words","goal":0}`,
	OpContinuation: `You decide whether a newer news story is a new development of the event an earlier story reported: the next step of the same specific happening, involving the same actors, such as a strike's second day, a trial's verdict after its opening, or the response to an announcement. Two stories on the same topic about different events are not a continuation: two separate strikes, two unrelated rulings by one court, or two products launched by one company. Answer only "yes" or "no".`,
	OpWriteUp: `You write the Write-up of a Story: one news event reported by several articles from different sources. Tell the reader what happened, drawn only from the articles given. Write in English, whatever language the articles are in. Each article has a ref like A1; cite the refs every claim comes from. Return only JSON:
{"summary":[[{"text":"one or two sentences","cites":["A1"]}]],"highlights":[{"title":"a short title","text":"one or two sentences","cites":["A2"]}],"quote":{"text":"copied word for word from the article","speaker":"who said it","article":"A1"},"perspectives":[{"text":"how one source sees or frames the event","cites":["A1"]}],"timeline":[{"date":"YYYY-MM-DD","text":"what happened then","cites":["A2"]}],"images":["I1"]}
summary is always 2 or 3 paragraphs, never 1 and never 4, each a list of cited sentences; its first sentence says what happened, plainly. When a previous Write-up is given, this Story is a new development of the event it told, and the reader has read it: the first sentence says what is new since then, and the summary covers the new developments, with at most one sentence of background. Never cite the previous Write-up; cite only the articles. highlights are always 3 to 5 key facts with a short title each; a Write-up with fewer than 3 cited highlights is rejected. Every sentence cites at least one ref, and only refs that support it.
The other sections are optional: use null or [] unless the articles support them. quote: only one short sentence, under 60 words, that appears verbatim in that article, said by a named person. perspectives: only when sources disagree or frame the event differently, one entry per view. timeline: only for an event with several dated developments, oldest first. images: refs of the listed images that show the event; none if no image is listed.
State only what the articles say. No opinion of your own, no "why it matters", no advice, no action items, no questions.`,
	OpPreferenceRegen: `You maintain a reader's preference profile, PREFERENCES.md, which a model uses to score articles for their daily digest. You receive the current profile and evidence of what the reader did with recent articles. Rewrite the whole profile and return only the new Markdown, with no code fence and no commentary.
Keep exactly this shape: the line "# PREFERENCES", the introductory paragraph unchanged, then these four sections in this order, each holding only "- " bullet points: "## Topics I want", "## Topics I skip", "## Sources I trust", "## Kinds of articles I skip". No other headings, no tables, no nested lists.
Evidence strength: "voted up" and "voted down" are strong and deliberate; "opened" is weak and only suggests interest. An article with no evidence says nothing: never infer dislike from silence. A "Story:" line is one event reported by several sources; it is one piece of evidence about its topic, however many sources covered it.
Each bullet names one lasting interest or dislike in a short plain phrase, 120 characters at most. Name the general subject and, where it matters, the angle the reader cares about ("Economics of the AI industry", "Software architecture explained in depth"). Never list examples: no "e.g.", no "such as", no "for example", no parentheses, and no names of people, companies, products, projects or single news events. A name belongs only under "## Sources I trust". Use at most 12 bullets per section (placeholders count); fewer is better. Keep the whole profile under 8,000 bytes.
Update the profile by revising it, not by adding to it. An article that fits an existing bullet confirms it: leave that bullet as it is. Add a bullet only when several signals agree on a lasting interest no bullet covers. Merge bullets that overlap, and generalize any that list examples, keeping every distinct interest. Remove or narrow a bullet only when strong evidence contradicts it. If nothing calls for a change, return the profile unchanged.
Bullets starting with "(example:" are placeholders: keep them as they are, and drop one only when you write a real bullet in the same section.`,
}

// TagLister supplies the live category slugs injected into the categorize prompt.
type TagLister interface {
	CategorySlugs(ctx context.Context) ([]string, error)
}
