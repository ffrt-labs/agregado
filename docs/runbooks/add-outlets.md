# Adding Outlets for Headlines

Headlines (#255) take Stories with Coverage of 3 or more: at least three
Sources typed Outlet or Roundup reporting one event. With few Outlets, most
days have no Headlines. This runbook adds Outlets for the tags you want
Headlines from, and measures the effect.

The candidates below were picked from Kagi Kite's feed lists,
[`core_feeds.py` and `kite_feeds.json` in kagisearch/kite-public](https://github.com/kagisearch/kite-public),
licensed [CC BY-NC 4.0](https://creativecommons.org/licenses/by-nc/4.0/).
Agregado uses them for personal, non-commercial reading only. Only the feed
URLs come from Kite; the selection, grouping and notes are ours.

## How they were picked

- Newsrooms that report events. One author's take is a Voice, so personal
  blogs and newsletters were left out. So were aggregators such as Google News
  or Reddit feeds, which repeat other Outlets' reporting under one Source.
- Several per tag that cover the *same* events, so their reports form Stories
  and reach Coverage 3. A tag with one good Outlet adds no Headlines.
- A section feed (World, Business, Technology) before a whole-site feed, to
  keep Enrichment volume down.
- English and German. Same-event matching works across languages (bge-m3
  embeddings), so a tagesschau report and a BBC report of one event form one
  Story.

The heading is the tag you are buying Headlines for. Agregado's tag comes
from the `categorize` call per Article, not from the feed, and Headlines cap
each tag at 2 by default.

"Volume" is a guess from the feed's scope, not measured. "Start set" is a
smaller first batch: subscribe it, measure for a few days, then add more. No
feed was fetched while making this list, so some may be dead.

### politics

World and European politics: wide coverage of the same events, so Stories reach Coverage 3.

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| BBC News: World | `https://feeds.bbci.co.uk/news/world/rss.xml` | en | mid | yes |  | core_feeds.py: World |
| DW: World | `https://rss.dw.com/rdf/rss-en-world` | en | mid | yes |  | core_feeds.py: World |
| The Guardian: World | `https://www.theguardian.com/world/rss` | en | high | yes |  | core_feeds.py: World |
| NPR: World | `https://feeds.npr.org/1004/rss.xml` | en | low | yes |  | core_feeds.py: World |
| The New York Times: World | `https://rss.nytimes.com/services/xml/rss/nyt/World.xml` | en | mid |  | paywalled, fetch may fall back to feed content | core_feeds.py: World |
| France 24 | `https://www.france24.com/en/rss` | en | high |  |  | core_feeds.py: World |
| Politico Europe | `https://www.politico.eu/feed/` | en | mid |  | EU focus | core_feeds.py: World; kite_feeds.json: Europe |
| Euronews: Europe | `https://www.euronews.com/rss?level=program&name=europe-news` | en | mid |  | EU focus | kite_feeds.json: Europe |

### politics (Germany, German)

German-language national news. Same-event matching is cross-language (bge-m3), so these join English reports of German events.

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| tagesschau | `https://www.tagesschau.de/infoservices/alle-meldungen-100~rss2.xml` | de | high | yes | every bulletin, the busiest feed here | kite_feeds.json: Germany |
| Deutschlandfunk: Nachrichten | `https://www.deutschlandfunk.de/nachrichten-100.rss` | de | high |  | short wire items | kite_feeds.json: Germany |
| ZEIT ONLINE | `https://newsfeed.zeit.de/all` | de | high |  | partly paywalled | kite_feeds.json: Germany |
| SPIEGEL: Schlagzeilen | `https://www.spiegel.de/schlagzeilen/index.rss` | de | high |  | partly paywalled | kite_feeds.json: Germany |
| ZDFheute | `https://www.zdf.de/rss/zdf/nachrichten` | de | mid | yes |  | kite_feeds.json: Germany |

### economy

Macro and business news from general newsrooms, not analysts' blogs (those are Voices).

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| BBC News: Business | `https://feeds.bbci.co.uk/news/business/rss.xml` | en | mid | yes |  | core_feeds.py: Business; kite_feeds.json: Economy |
| DW: Business | `https://rss.dw.com/rdf/rss-en-bus` | en | low | yes |  | core_feeds.py: Business; kite_feeds.json: Economy |
| The Guardian: Economics | `https://www.theguardian.com/business/economics/rss` | en | low | yes |  | kite_feeds.json: Economy |
| The New York Times: Economy | `https://rss.nytimes.com/services/xml/rss/nyt/Economy.xml` | en | low |  | paywalled | core_feeds.py: Business; kite_feeds.json: Economy |
| CNBC: Economy | `https://www.cnbc.com/id/20910258/device/rss/rss.html` | en | mid |  |  | kite_feeds.json: Economy |
| Handelsblatt: Schlagzeilen | `https://www.handelsblatt.com/contentexport/feed/schlagzeilen` | de | high |  | paywalled | kite_feeds.json: Germany |

### tech

Tech newsrooms that cover the same launches, outages and rulings.

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| Ars Technica | `http://feeds.arstechnica.com/arstechnica/index` | en | mid | yes |  | core_feeds.py: Technology |
| The Verge | `https://www.theverge.com/rss/index.xml` | en | high | yes |  | core_feeds.py: Technology; kite_feeds.json: Smart Home |
| BBC News: Technology | `https://feeds.bbci.co.uk/news/technology/rss.xml` | en | low | yes |  | core_feeds.py: Technology |
| The Guardian: Technology | `https://www.theguardian.com/uk/technology/rss` | en | mid |  |  | core_feeds.py: Technology |
| TechCrunch | `https://techcrunch.com/feed/` | en | high | yes | up-heavy | core_feeds.py: Technology |
| The Register | `http://www.theregister.co.uk/headlines.atom` | en | high |  |  | core_feeds.py: Technology |
| Engadget | `https://www.engadget.com/rss.xml` | en | high |  | gadget-heavy | core_feeds.py: Technology |

### science

Science desks of general newsrooms plus two science newsrooms.

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| BBC News: Science & Environment | `https://feeds.bbci.co.uk/news/science_and_environment/rss.xml` | en | low | yes |  | core_feeds.py: Science |
| NPR: Science | `https://feeds.npr.org/1007/rss.xml` | en | low | yes |  | core_feeds.py: Science |
| The Guardian: Science | `https://www.theguardian.com/science/rss` | en | low | yes |  | core_feeds.py: Science |
| DW: Science | `https://rss.dw.com/xml/rss_en_science` | en | low |  |  | core_feeds.py: Science |
| The New York Times: Science | `https://rss.nytimes.com/services/xml/rss/nyt/Science.xml` | en | low |  | paywalled | core_feeds.py: Science |
| New Scientist | `https://feeds.newscientist.com/home` | en | mid |  | partly paywalled | core_feeds.py: Science |
| Science: News | `https://www.science.org/rss/news_current.xml` | en | low |  |  | core_feeds.py: Science |

### health

Health news; fewer events reach Coverage 3 here, so only add it if you want health Headlines.

| Outlet | Feed | Lang | Volume | Start set | Notes | In Kite's list |
|---|---|---|---|---|---|---|
| tagesschau: Gesundheit | `https://www.tagesschau.de/wissen/gesundheit/index~rss2.xml` | de | low |  |  | kite_feeds.json: Healthcare, Germany |
| ZEIT ONLINE: Gesundheit | `https://newsfeed.zeit.de/gesundheit/index` | de | low |  |  | kite_feeds.json: Healthcare, Germany |
| SPIEGEL: Medizin | `https://www.spiegel.de/wissenschaft/medizin/index.rss` | de | low |  |  | kite_feeds.json: Healthcare, Germany |
| Deutsches Ärzteblatt | `https://rss.aerzteblatt.de/rss/news.asp` | de | mid |  | trade press | kite_feeds.json: Healthcare, Germany |

## Steps

1. **Measure before.** On the server, in the Agregado checkout:
   `make outlet-stats` (or `make outlet-stats DAYS=7`). It prints the Sources
   by type and, per Digest, the Articles enriched in its window, the Stories,
   the Stories eligible for Headlines (Coverage at or above the Headlines
   minimum and not Skipped) and the Headlines the Digest carries. Keep the
   output. Each computed Digest's Langfuse trace also carries `story_count`
   and `headline_count` metadata.
2. **Subscribe in Miniflux, not Agregado.** Either import
   [`kite-outlets.opml`](kite-outlets.opml) (Miniflux: Settings > Import),
   which creates the categories `Outlets: <tag>` for the start set and
   `Outlets: <tag> (more)` for the rest, then delete the "(more)" feeds you
   don't want yet. Or add the start-set feeds one by one (Feeds > Add). A
   feed Miniflux cannot fetch shows an error on its feed page: drop it.
3. **Type each new feed Outlet** in the PWA (Settings > Sources). An untyped
   Source is a Voice, and a Voice's Articles never join a Story. Articles
   enriched before the feed was typed stay out of Stories.
4. **Watch the budget.** Every new Article costs `article_summary`,
   `categorize`, `preference_score`, one embedding, and up to
   `STORY_NEIGHBOURS` `story_match` calls. Workers AI's free tier is 10,000
   neurons a day. Watch the `ai: usage` log (`neurons` per call) for a day
   after subscribing. If the day's total nears the limit, drop high-volume
   feeds first, or route operations to a fallback provider with
   `AI_OPERATION_MODELS` (README, "Model providers").
5. **Measure after**, at least three Digests later: run `make outlet-stats`
   again and post both outputs on #255 (Sources by type; Stories, eligible
   Stories and Headlines per Digest; before and after).
