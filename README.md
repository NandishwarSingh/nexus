# Nexus

[![ci](https://github.com/NandishwarSingh/nexus/actions/workflows/ci.yml/badge.svg)](https://github.com/NandishwarSingh/nexus/actions/workflows/ci.yml)

A private internet for one person. It runs on an old laptop at home and brings in articles, posts, videos, songs, podcasts, pictures and live radio from sources you pick, in one feed, next to your own films, music and files. An FPGA board can be the key to the personal part.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/home-dark.jpg">
  <img src="docs/img/home-light.jpg" alt="The home page: a column of posts with a picture from Mars on top, live radio and a new topic beside it" width="100%">
</picture>

Nexus is a working name, and this is young: it was built in days and one person uses it. [PLAN.md](PLAN.md) says what is done, with evidence, and what isn't. Every step there is an issue.

## What it does

- One feed. Of every ten things, four are from what you like, four are close surprises and two are new topics or kinds
- Feeds, YouTube channels, podcasts, Bluesky, Mastodon, Lemmy, Hacker News, public Telegram channels, Wikimedia Commons, xkcd and internet radio. It only reads what those sites offer for reading
- Everything is checked before it gets in. A source can say what a title must and must never be about, adverts, reactions, teasers and gossip are dropped, and so is anything that did badly with the people who saw it. The app lists what was turned away and why, and you can overrule it
- A second, public address for friends, if you want one. They can read the feed and the map and nothing else
- Upload a whole folder. Films, series and songs are sorted by themselves, converted when a phone can't play them, and show up in the feed
- PDFs, Office files, e-books, text and exported WhatsApp chats are read page by page, so you can search inside them
- A map of how things are connected, with the source of every link
- An app you can put on the iPhone's home screen. It opens at once with what it fetched the time before, also when the hub is off
- Search YouTube, songs, podcasts, Hacker News, GitHub, Wikipedia, papers, the Internet Archive and pictures from one box, and bring a thing in with one tap
- What plays next is picked by your own feed. Playlists, mixes for the day, and a page to scroll through short videos, with the next ones loaded ahead
- With your own Claude signed in it learns your taste from what you like and skip, and in goal mode part of the feed helps with goals you wrote down. One switch turns it off
- Bookmarks with the page's text kept, from a button in the browser or the phone's share button
- An MCP server with 49 tools, so Claude Code or another assistant can read and change nearly all of it. Switches say what it may see, every read is logged and every change can be undone. No tool deletes a file or opens the lock
- Personal things are encrypted. A master password opens them, and so does the board if you set one up

It doesn't download anything copy-protected, and there are no torrents.

## Running it

You need Go 1.26, Node 22 or newer with pnpm, and `ffmpeg` and `pdftotext` on the machine that runs it.

```bash
git clone https://github.com/NandishwarSingh/nexus && cd nexus
(cd web && pnpm install && pnpm build)
cd hub && go build -o nexus ./cmd/nexus
NEXUS_DATA=./data NEXUS_SEED=../deploy/sources.example.json NEXUS_OPEN=1 ./nexus serve
```

Then open http://localhost:8484. `NEXUS_OPEN=1` lets everyone on that machine in, so use it only to try things out. `sources.example.json` is what the picture above was made with; copy it and put your own topics in.

### On a server at home

The hub listens on loopback only. [Tailscale](https://tailscale.com) stands in front of it, gives it HTTPS and says who is asking.

1. Put your settings in `/etc/nexus/nexus.env` ([example](deploy/nexus.env.example)) and your topics in `/etc/nexus/sources.json`
2. `deploy/deploy.sh HOST` builds here, copies one file over and starts it. If the new version doesn't answer, the old one comes back
3. `tailscale serve --bg --https=443 http://127.0.0.1:8484` on the server

Reddit turns programs away, so its posts come through [a reader on Apify](https://apify.com/dami_studio/reddit-scraper). Put an Apify key in a file only the hub can read and name it in `NEXUS_APIFY`, as in the example. Each community is read three times a day, only the posts of the last day with their top comments, for about a cent. One read can never cost more than two. Without a key the hub asks a public archive, which isn't always up. A community is a source like any other: `{"kind": "reddit", "url": "https://reddit.com/r/name"}`.

The map starts from the `nodes` in that file and grows a little every night with what Wikidata knows about them. Give each one its page there, `"Wikidata": "Q14579"`, or `"none"` if it doesn't have one. Several things can share a name, so without it the hub only takes a page when its kind (`Person`, `Film`, `Song` and so on) fits and no other page does. If it can't tell, it leaves the thing alone. Changing the page later takes out what the wrong one brought in.

A topic with `"private": true` is only ever shown to you. Visitors don't get its name, its posts or its pictures, and it can't have a place on the map.

To let friends look, set `NEXUS_GUESTS` and `NEXUS_SHARE` as in the example and run `tailscale funnel --bg --https=8443 http://127.0.0.1:8485`. That address works for anyone who has it. The Home lab page has the link and a switch to close it. [docs/security.md](docs/security.md) says what visitors can reach.

### With an assistant

```bash
claude mcp add --transport http --scope user nexus https://home.example.ts.net/mcp
```

What an assistant reads goes to the company behind it. The Claude page in the app has the switches and a list of what was changed, with an undo for each.

## The board

The key can live on a [Numato Mimas A7 Mini](https://numato.com/product/mimas-a7-mini-fpga-development-board/): a small RISC-V processor at 100 MHz running [mlkem-native](https://github.com/pq-code-package/mlkem-native), with an ML-KEM-768 key only it knows. While it's plugged into the hub, everything is open. Pull it out and everything locks.

On the real board opening a key takes 0.13 seconds and worked 100 times out of 100. All 35 official ML-KEM-768 test vectors pass on it, 25 for making keys and 10 for opening.

How to build it, test it and give it a key: [board/README.md](board/README.md). What it protects against and what it doesn't: [docs/security.md](docs/security.md). Read that before trusting it.

## How it's put together

```mermaid
flowchart LR
  web[Phone or laptop] -- HTTPS over Tailscale --> hub
  ai[Assistant] -- MCP --> hub
  hub[Hub, one Go program] --> pub[(Public things<br>SQLite)]
  hub --> own[(Personal things<br>encrypted SQLite and age files)]
  src[Feeds, channels, stations] --> hub
  board[FPGA board] -- USB serial, keys only --> hub
```

| Folder | |
|---|---|
| `hub/` | the server: fetching, ranking, the library, the lock, MCP |
| `web/` | the app, React on [hosanna-ui](https://github.com/NandishwarSingh/hosanna-ui) |
| `board/` | the design for the FPGA, its program and a simulator |
| `deploy/` | the systemd unit and the deploy script |

## Tests

```bash
(cd hub && go vet ./... && go test ./...)
(cd web && pnpm build && pnpm test)
```

CI also builds the board's program and runs the official ML-KEM vectors against the design in simulation.
