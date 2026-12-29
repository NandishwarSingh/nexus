# Nexus: plan

A private internet for one person. One feed for articles, videos, films, songs, podcasts, images and live radio, a map of how all of it is connected, and your own files beside it. It runs on an old laptop at home, works from a phone and another laptop over a private network, and the personal part is locked by an FPGA board you can hold in your hand. Finished means one person uses it every day instead of the usual apps, and the hub's disk gives away nothing personal without the board or the master password.

Written 2026-12-28. Nexus is a working name.

Rules for this file:

- It is the source of truth. Every step is also a GitHub issue and follows this file, so change the step here and not the issue.
- A step is done only when its "Done when" holds as written, with the evidence in its status. If it holds in part, the status says which part.
- Step ids never change. A new step takes the next free number in its phase, a dropped step stays and is marked dropped.
- The pass marks are first guesses until something has been measured. Changing one is a decision and gets a dated line below.

## What it has to run on

- Hub: an old laptop with about 6 GB of free memory, about 360 GB of disk and a 4 GB graphics card. It can be offline for hours at a time, so the phone and laptop need their own offline copies.
- Link from outside: about 11 Mbit/s, enough for one 1080p video at a time.
- Board: Numato Mimas A7 Mini (Artix-7 XC7A35T). USB serial moves about 1 MB/s, so files never go through it, only keys.

## Decisions

- 2026-12-28: the board locks personal things only (history, likes, notes, own files, the ranking profile). Public content stays open.
- 2026-12-28: the board is the everyday key. A master password opens everything by itself and is also the recovery key.
- 2026-12-28: a personal thing stays where it was made, plus one encrypted copy on the hub. Devices don't copy to each other.
- 2026-12-28: only the owner deletes personal things, by hand. No job, rule or assistant can.
- 2026-12-28: downloads stay if they were watched and liked, or probably will be watched. The rest gets replaced, after 30 days in a bin.
- 2026-12-28: every ten cards are 4 from what you already like, 4 close surprises and 2 new niches or content types. If one kind runs short, show fewer cards.
- 2026-12-28: one program and one SQLite database. Six gigabytes of memory doesn't leave room for a search server, a graph database and a queue.
- 2026-12-28: Go for the hub (one file to copy over, and ML-KEM is in its standard library), React on hosanna-ui for the app.
- 2026-12-28: only things that are allowed to be downloaded get downloaded. Copy-protected shows and films are cards that open the app they live in. No torrents.
- 2026-12-28: MCP clients get read access and a suggestion box. Personal things stay out unless the owner allows one item at a time.
- 2026-12-28: it gets goals of its own, inside purposes and limits only the owner can write, with one switch that stops all of it. It can't touch the lock, personal things, its own code or its own limits.
- 2026-12-28: it talks, by text first and then by voice.
- 2026-12-28: search picks its route per question. Published comparisons (https://arxiv.org/html/2502.11371v2) find plain search better for simple questions and graphs better when an answer needs several links, so the graph route has to earn its place on our own questions.
- 2026-12-28: the thinking is done through the owner's own AI subscription, inside a nightly cap, and not by a model on the hub. Local models are parked for now, and so are the steps that need one. Personal things still don't go to it unless the owner allows an item.
- 2026-12-28: the app is laid out like YouTube and Reddit mixed, in the look of hosanna-ui. Big pictures, a player page with what's next, and a page and threads for every topic. No logos, names or colours of theirs.
- 2026-12-28: videos and songs play on home itself, mixed in with everything else. Things on YouTube play in its own embedded player and by its rules: it stays visible, one at a time, no background play (https://developers.google.com/youtube/terms/required-minimum-functionality). Our own files play in our player.
- 2026-12-28: locked files use the age format (https://github.com/FiloSottile/age) with the board as a hardware plugin, so they can still be opened with a well-known tool if this project is gone.
- 2026-12-28: the board starts from an MIT design that already runs ML-KEM-768 on the same chip (https://github.com/rajibdash/mldsa-fpga). It is new and its author calls it a demo, so it gets tested like our own code. The fallback is mlkem-native in C on a small RISC-V core.

- 2026-12-28: home is one column of posts, like Reddit, with other things in the space beside it. A wall of cards was tried first and lost.
- 2026-12-28: uploaded films, series and songs are never replaced, and they show up in the feed next to everything else.
- 2026-12-28: uploaded documents and exported chats are locked like other personal things, but can be read over MCP while the vault is open. Each one has a switch and every read is logged. What an assistant reads leaves the house, and chats hold other people's words too, so the switch matters. This replaces the one-item-at-a-time rule for uploads. History, likes and notes stay out.
- 2026-12-28: the whole thing gets built now, without waiting for each phase's gate. Gates that need weeks of use stay open until they have been met.
- 2026-12-28: the board runs mlkem-native in C on a PicoRV32 after all, the fallback from the line above. It has reviewed code and tests behind it, it opens a key in 0.13 seconds, and the ready-made design would have been hard to trust.
- 2026-12-28: no age plugin. Files are ordinary age files, and the key to them is wrapped once per way in, in a small file of our own. A plugin would have meant one trip to the board for every file.
- 2026-12-28: signing in is done by the private network, which already knows who is asking. A passkey on top would protect against someone holding an unlocked phone, and the lock does that for personal things.
- 2026-12-28: the ad blocker is not switched on for all devices by itself. When the hub is off, or its internet is, they couldn't look up names, so that's the owner's choice.
- 2026-12-28: the feed comes only from what the owner said they like, in the sources file. The browser's history was used for a day and filled it with things nobody asked for, so it no longer decides anything.
- 2026-12-28: a topic is no longer a list of channels to trust. Each source says what its titles must and must never be about, and everything is judged at the door. When in doubt it stays out: a feed with less in it beats one that annoys.
- 2026-12-28: friends get a public address that only reads, before there is any chat. It's a separate server in the same program, so nothing personal is one forgotten check away.
- 2026-12-28: Reddit is read through Apify, by the row. Reddit's own way in needs a key the owner doesn't have. Once a day for each community, the best of the week, and every run has a price it can't go over.
- 2026-12-29: assistants may change things now, not only suggest. The suggestion box meant every small job needed two visits. Instead every change is written down in the locked part and can be taken back, there's a switch for it, and deleting files, the lock and the password are out of reach.
- 2026-12-29: likes, history, notes and goals can be read by assistants when their switch is on. Without them no assistant could say why something is in the feed.
- 2026-12-29: Claude helps choose what's in the feed. It gets titles of what was liked, saved, opened and skipped, the topics and the goals, and nothing from files, chats, notes, bookmarks or private topics. One switch turns it off, and the feed works without it.
- 2026-12-29: a like on a song is about that song and songs that sound like it. Topics are too wide for music.
- 2026-12-29: Reddit is only read for the last day and three times a day, so nothing stale comes in. This replaces the best of the week.
- 2026-12-29: videos from Reddit and podcast episodes that passed the check are kept at home, up to 100 GB, the oldest go first and never one that was liked or saved. YouTube is only ever played in its own player.
- 2026-12-29: our own controls lie over YouTube's player, because what it suggests at the end isn't ours to choose. That's fine for one person at home and would not be for a public site.
- 2026-12-29: home is a grid of cards on the laptop and one column on the phone. This replaces the one column of 2026-12-28. What was good about the column stays: a mix of everything, the news beside it, and things that play in place.
- 2026-12-29: study mode reads its posts from a folder on the hub that only the owner fills. The posts never go into this repository and visitors never hear of them.
- 2026-12-29: on a phone the next reel creeps along silently instead of standing still, because YouTube's player darkens every video that starts from a standstill. It costs the first two or three seconds of a reel.

## Phases

| Phase | Name | Starts after | Gate |
|---|---|---|---|
| A | The board opens a file | now | A file locked on the hub opens with the board in under a second, 100 times out of 100, and never opens without the board or the master password. The official ML-KEM-768 vectors pass on the real board |
| B | A feed worth opening | now | Opened on 6 of 7 days in a row, with at least 1 in 4 close surprises liked or finished |
| C | The map | B | Someone who hasn't seen it gets from a thing they like to a new thing they save in under a minute, and every link on the way shows its evidence |
| D | A library that looks after itself | B | 14 days without touching it, storage never over its limit, and nothing liked was removed |
| E | Personal things, locked | A, B | A copy of the hub's disk shows nothing personal without the board or password, and a full restore onto a clean machine matches every checksum |
| F | It learns by itself | C, E | After four weeks at least two sources it found itself are still in use, and the share of cards liked is no lower than before |
| G | Friends | E | Two friends chat through it for a week and the hub can't read a single message |
| H | Its own goals, and a voice | C, E, F | In four weeks it sets at least five goals of its own and finishes three inside their limits, at least one leads to something saved that no source had brought in, and nothing it did went past its limits |

A, B and C together are the first version. H doesn't wait for G.

## Where it stands on 2026-12-29

The hub runs on the old laptop and the app opens over the private network: feed, map, library with uploads, lock, assistant access, and an ad blocker beside it. The board works as the key on the real hardware, but its own key hasn't been written into it for good yet.

A quality check decides what gets into the feed, Claude marks what fits the owner best and can weigh their goals, and what plays next is always chosen here. Since 29 December there are playlists, bookmarks, a search of nine other places and a page to scroll through, and assistants can do most things in it with an undo for each. Friends can look at the feed and the map on a public address.

What waits for the owner: writing the board's key (A6) and putting the app on the iPhone (B22). Most steps marked partial need days of use or a check that hasn't been done.

## Phase A: The board opens a file

The riskiest technical part, so it goes first. If it doesn't fit on the board, the lock needs a different design and it's better to know now.

### A.1 Groundwork

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A1 | Repository layout and CI: hub, web, board and docs folders, build and tests on every push | CI passes on main, and a test broken on purpose makes it fail | done 2026-12-28: CI is green on main at 6056057, and a map test broken on purpose on a side branch turned the web job red (run 52209608982) | infra | |
| A2 | Write down what the lock protects against and what it doesn't | docs/security.md lists each attacker (stolen disk, stolen board, both together, hub taken over with the board plugged in) with what they get, and every claim names its test or says untested | done 2026-12-28: docs/security.md lists twelve kinds of attacker, and each one names its test or says it wasn't tested | security | |
| A3 | Lock files in the age format, with the board as an age hardware plugin using ML-KEM-768 together with an ordinary elliptic curve key | A locked file opens with the standard age program and our plugin, the official ML-KEM vectors pass, and changing, swapping, dropping or cutting off any chunk is refused in tests | partial 2026-12-28: files are in the age format with its ML-KEM-768 and X25519 keys, and changed, cut or swapped ones are refused in tests. There is no age plugin (see Decisions), and opening one with the standard age program hasn't been tried | security | |

### A.2 On the board

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A4 | Port the ready-made ML-KEM-768 design for this chip to the Mimas A7 Mini, without the signature, secure boot and DDR3 parts | It meets timing, the space used is written down, and every official decapsulation vector passes over USB on the real board | done 2026-12-28: built from the fallback, mlkem-native on a PicoRV32. Timing is met at 100 MHz with 1.4 ns to spare, it uses 1,214 lookup tables, 33.5 of 50 block RAMs and 4 DSPs, and all 35 official vectors pass on the real board | board | |
| A5 | Serial protocol between hub and board with lengths, checksums and timeouts | 10,000 random and broken frames don't hang the board, and pulling the cable in the middle of a request recovers after plugging it back in | done 2026-12-28: 10,000 broken messages and 10 disconnects in the middle of an answer, and the board answered again each time. The disconnects were made in software on the USB port, not by hand | board | |
| A6 | Where the board keeps its key, and how the key gets there once | No serial command returns the key, and docs/security.md records what came out when we tried to read it through the programming port, since that port shares the same USB cable | partial 2026-12-28: no message gives the key back, and board/scripts/seal.sh has put a fresh key into the real chip's memory. It hasn't been written to the flash, and reading it out through the programming port hasn't been tried | board, security | |

### A.3 Put together

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A7 | Lock one file on the hub and open it with the board | Opens in under a second in 100 of 100 runs, and fails in 100 of 100 runs with the board unplugged or holding a different key | done 2026-12-28: 100 of 100 opened in 0.13 seconds each. 100 of 100 changed capsules and 100 of 100 made for other keys gave nothing, and with the board disconnected it's refused | security | |
| A8 | Master password as the second way in, with guessing made slow by Argon2id | It opens the file with no board, one guess costs at least half a second and 256 MB on the hub, and after a password change the old one fails without encrypting the files again | done 2026-12-28: opens with no board. One guess took 544 ms and 256 MB on the hub, and after a change the old password fails while the files stay as they are | security | |

## Phase B: A feed worth opening

The riskiest human part. If it isn't opened every day, nothing after this matters.

### B.1 Sources

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| B1 | Database for items, sources and what was done with each item, with timestamped migrations | Migrations apply to an empty database and roll back cleanly, and the same item from two sources is stored once | done 2026-12-28: hub/internal/store tests go up, back to nothing and up again, and store one item for four ways of writing its address | hub | |
| B2 | Fetchers for RSS and Atom, podcasts, video channel feeds, GitHub releases and arXiv | 20 real sources run for 48 hours with no duplicates, unchanged feeds aren't downloaded again where the server supports it, and a dead source backs off and shows as failing | partial 2026-12-28: 146 sources are running, but not for 48 hours yet. arXiv isn't in use | hub | |
| B3 | Article reader that turns a page into clean text and pictures | 30 pages from different sites are readable, and a test page full of scripts and trackers makes no request to anyone else | partial 2026-12-28: articles are readable in the app and scripts are taken out. The 30-page check hasn't been done | hub, web | |
| B4 | Cards for shows, films and songs that live in another app | 20 titles open in the right place on the phone, and nothing copy-protected is stored | todo | web | |
| B5 | First sources and favourites, kept in a file outside the repository | The file loads, an example with made-up entries is in the repo, and a check fails the build if the real one is ever added | done 2026-12-28: the file loads, deploy/sources.example.json has made-up topics, and CI fails if another one is added | hub | owner |
| B23 | First interests from what was already watched and searched: YouTube, YouTube Music and Google searches in the browser's own history | Channels, artists and topics come out ranked with the count behind each, sensitive searches are dropped before anything is stored, and none of it is in the repository | done 2026-12-28: 65 interests with their counts, from the browser's own history. Sensitive searches were dropped before anything was stored, and none of it is in here | ranking, hub | |
| B17 | Posts from Reddit, Mastodon and Bluesky through what they offer publicly, and links only for Instagram and X | Ten real accounts or communities run for 48 hours with no duplicates and inside each site's limits, and one that refuses us shows as failing and isn't retried in a loop | partial 2026-12-29: Bluesky, Mastodon and Lemmy work. Reddit comes through a reader on Apify, three communities, three times a day, only what's from the last day, with pictures, videos and top comments. Posts leave the feed after two days unless they were liked or saved. The 48 hours haven't been run yet | hub | |
| B18 | Pictures from Wikimedia Commons and NASA | 200 pictures come in, each showing who made it and its licence, and none comes twice in different sizes | partial 2026-12-28: Commons pictures come in with their maker and licence, 37 so far | hub | |
| B19 | Save any page for good from the share menu, with a Shortcut on the iPhone and a button in the laptop's browser | A shared page shows up within 10 seconds, still opens with its pictures when the original site is blocked, and is never replaced by the library's clean-up | todo | hub, web | |

### B.2 Screens

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| B14 | A clickable mock of home, the item page, a topic page and the map, before any real screen is built | The owner has used it on the phone and the laptop, asked for changes and got them, and the agreed screens are in docs/ | partial 2026-12-28: the owner used the mock and asked for changes, and the app follows it. The screens aren't in docs/ | web | owner |
| B6 | Sign-in with a passkey, reachable only on the private network | A device that was never paired is refused, too many wrong tries get a 429, and the port doesn't answer from the public internet | done 2026-12-28: with the private network's own login and not a passkey (see Decisions). A machine on the deny list and another login get 403, wrong passwords get a wait after five, and the hub listens on loopback only | hub, security | |
| B7 | Home on phone and laptop: a grid of cards on the laptop and one column on the phone, the same frame for articles, videos, songs, podcasts, pictures and posts, with news, songs, radio and new topics among them | 500 posts scroll at 60 fps on the phone, the side boxes move between posts where there is no space for them, and loading, empty, offline and failed all have a designed screen | partial 2026-12-28: built for phone and laptop, light and dark. Scrolling speed hasn't been measured | web | |
| B20 | Videos play on home: a silent preview when a card is in the middle of the screen, tap to play, and a small player that stays while browsing | Previews start within a second on the phone and only one runs at a time, the small player survives moving between five screens, and videos that don't allow embedding open in their own app | partial 2026-12-28: built. Not tried on the real phone | web | |
| B21 | Songs on home: song cards in the feed, a row of songs, and an endless mix that starts from any song | A mix plays 20 songs in a row without a repeat and follows the 40/40/20 split, and a skipped song changes what comes next | partial 2026-12-29: songs in the feed, a row, playlists and mixes for the day. A like or a skip counts for that song and for songs that sound like it, not for its topic, and what plays next is chosen here. The 20-song check hasn't been done | web, ranking | |
| B15 | Item page: the player or article on top, what's next beside it, and a thread below with the owner's notes, comments saved from the source and why it was shown | One item of every type opens in under a second on the private network, a note and its replies survive a restart, and a saved comment with a script in it does nothing | partial 2026-12-28: built for every type. Opening times haven't been measured | web, hub | |
| B16 | A page for every topic, like a small community: follow, mute, and sort by best, new or top | Muting a topic takes it out of the next cards, the three orders give the right first ten on test data, and a new topic from B11 gets its page by itself | partial 2026-12-28: built. The three orders have no test | web, ranking | |
| B12 | Offline copies on phone and laptop | With the hub switched off the last 200 cards still open, and likes made offline arrive after it comes back | partial 2026-12-29: the app opens with the feed it fetched the time before and asks the hub afterwards. In Chrome on a laptop the page stood after 0.2 s while the hub didn't answer. Likes made offline are not kept, and the app says so | web | |
| B22 | An app for the iPhone's home screen: icon, full screen, no browser bars, and the last feed still there without a connection | Added from Safari it opens full screen on the real phone, starts with the hub switched off, and picks up a new version by itself within a day | partial 2026-12-28: opens with the hub off in Chrome at phone size. Not tried on a real iPhone | web | |

### B.3 What it shows

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| B8 | Like, skip, save and finished, each with undo | Each one changes the next cards, undo puts them back, and all of it survives a restart of the hub | partial 2026-12-28: all four work with undo and survive locking and a restart | hub, web | |
| B9 | The 40/40/20 mix | In 1,000 simulated cards every ten hold 4, 4 and 2, and with one pool empty it shows fewer cards and doesn't fill up from another | done 2026-12-28: rank tests hold 4, 4 and 2 in every ten, and with an empty pool there are fewer cards | ranking | |
| B10 | Close surprises with a "because you like" line | In a sample of 50, each one has a real stored link to something liked and none was shown before | partial 2026-12-28: every surprise names the liked thing it comes from. The sample of 50 hasn't been checked | ranking | |
| B11 | New niches and content types, one new thing at a time: a new niche in a familiar format, or a new format on a familiar topic | Never two in a row from the same field, "keep" gives the niche a week in the feed before it stays or goes, and "not now" keeps it away for 30 days | partial 2026-12-28: trials with keep and not now work. The week and the 30 days haven't passed | ranking | |
| B24 | A check at the door: what doesn't fit its topic, adverts, reactions, gossip, clickbait and things that did badly with the people who saw them never get in | Every title let in on one day is read by hand and none is in the wrong topic, and what was turned away is listed with its reason and can be let in by the owner | partial 2026-12-28: all titles let in from the real sources were read, and what was wrong was fixed. The list is in the app. Reading each thing for how interesting it is works in tests and starts once H13 is signed in | hub, web | |
| B25 | Search other places from the search page and bring a thing in with one tap | A search asks YouTube, songs, podcasts, Hacker News, GitHub, Wikipedia, papers, the Internet Archive and pictures at once, a slow one doesn't hold up the others, and what's brought in is in the feed and can be taken out again | partial 2026-12-29: all nine answer in 0.6 to 5.5 seconds, bringing in and taking out is tested. YouTube's search isn't an official one, so it can break | hub, web | |
| B26 | Playlists, with cards for them and for mixes in the feed | A list can be made, sorted, played in its order and brought back after removing it, and it's in the locked part | done 2026-12-29: tests cover all of it, and it was tried in the browser on phone and desktop sizes | hub, web | |
| B27 | A page to scroll one video at a time over the whole screen: shorts, videos from Reddit and own clips | 50 things in a row on the phone without a stall, only one plays at a time, and it isn't empty when everything new was seen | partial 2026-12-29: videos only, since the owner asked for that. The next two are loaded while one plays, and in Chrome on a laptop the next one runs 0.35 s after the key is pressed. No maker comes twice within 30 videos when there are enough of them. A channel's most watched shorts come in without waiting for the reader. Not tried on a real phone | web, hub | |
| B28 | What plays next is always picked here, never by YouTube | A song or a video goes on to ours in 20 of 20 tries, and nothing in the player leads to YouTube's own suggestions | partial 2026-12-29: own controls over the player, own end card and own next list, tried on a handful. The 20 tries haven't been done | web, ranking | |
| B29 | Claude reads the owner's taste, marks what's in the feed, and looks for more | Of the 50 things it marks highest at least 60 percent are liked or finished, against the same number without it | partial 2026-12-29: 311 things marked on a copy and 11 brought in from other places, all fitting when read by hand. The comparison needs weeks of use | hub, ranking | |
| B30 | Goal mode: part of the feed helps with goals the owner wrote down, through things they'd enjoy anyway, with a switch and three strengths | With it off nothing about goals is asked or shown, with it on the share is met within one card in ten, and every such card says how it helps | partial 2026-12-29: tests hold the first two, and the cards say how. Whether it helps anybody takes months to know | hub, web, ranking | |
| B31 | Study mode: lessons, questions, videos and shorts from a folder the owner fills, opened over the page they were tapped on | New posts show without a restart, every kind opens and closes with the back gesture, and a visitor gets a 404 for all of it | partial 2026-12-29: all of it is in and tested on a copy, the back gesture on a real phone isn't | web, feed | |
| B32 | A switch on home between study, both and fun | It is on home only, stays as it was after a restart, and in the mixed feed no two study posts stand next to each other while the feed lasts | done 2026-12-29: the switch shows on home only, and web/test/rules.test.ts covers the mixing | web | |
| B33 | Wrong answers come back after three days | Answers are kept in the vault, a wrong one is due on the third day and a right one never, and nothing is written while it's locked | done 2026-12-29: hub/internal/hub/study_test.go and web/test/rules.test.ts | vault, web | |
| B34 | Reels that look right on a phone | At 402 by 874 with a phone's name the video fills the screen, starts within half a second of a swipe, and YouTube's own button doesn't show on it, in 20 of 20 swipes | partial 2026-12-29: 4 of 4 swipes on a copy, started after 0.35 s. The first video of a visit still shows the button | web | |
| B35 | Start over: forget what was liked, skipped and opened, with a way back | After it nothing learnt is left and what was saved is, and undo brings all of it back | done 2026-12-29: hub/internal/hub/afresh_test.go | vault, web | |
| B13 | One week of real use | Seven days of opens, likes and skips are recorded and compared with the gate | todo | ranking | owner |

## Phase C: The map

### C.1 Links

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| C1 | People, works, topics, places and groups, and the links between them, filled from open data like Wikidata and MusicBrainz | Every link has a source and a date, and a query for links without one returns nothing | partial 2026-12-28: links need a source, or they are refused. Filled from the owner's file and names found in items, not from MusicBrainz. Since 29 December ten things are looked up together, one request a second, and a refusal is waited out instead of ending the night | graph | |
| C2 | Match names in articles and videos to the right person or thing | At least 90% right on 200 mentions checked by hand, and unsure ones are left unlinked | partial 2026-12-29: things are matched with a Wikidata page by kind, and left alone when more than one fits. Of 64 things looked up by hand, a search by name found 23, 0 wrong and 41 left alone. Names made of ordinary words, such as the song "Wrong", only count next to something tied to them. The 200 mentions haven't been checked by hand | graph | |
| C3 | Tap anything and see everything connected to it | Opens in under 300 ms on the phone with 100,000 links stored | partial 2026-12-28: built. Not measured on the phone | graph, web | |
| C4 | Find how two things are connected | The shortest path comes back with its evidence in under a second on 100,000 links, and it says so when there isn't one | done 2026-12-28: a test finds paths with their links on 100,000 links, and says so when there is none | graph | |
| C5 | A map you can move around in on a phone | A busy topic shows at most 40 names with a way to see more, labels don't overlap, and it pans at 60 fps | partial 2026-12-28: tests keep labels apart and names in place. Speed hasn't been measured | web | |
| C7 | Pick close surprises from the map | Over two weeks the share liked is at least as good as in B13 | todo | ranking, graph | |

### C.2 Search that uses the map

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| C6 | Search over everything by words, with other spellings, both languages and related words added to each item overnight | For 50 questions written beforehand the right item is in the first five at least 40 times, in under 300 ms | partial 2026-12-28: words in any language work. The 50 questions haven't been written | hub | |
| C8 | 100 real questions with their right answers, a third of them needing two links or more | They are written before the search they test, and the score of C6 on each kind is recorded | todo | search | owner |
| C9 | Read the question first: who, what, when, which language, and whether the map is needed at all | The right route is picked for at least 85 of the 100, and simple questions take no longer than with C6 alone | todo | search | |
| C10 | Start from the best hits and let importance spread through the links (personalised PageRank), so things reached from several sides rise | On the questions needing two links or more, the right item is in the first five at least 15 points more often than with C6, in under a second on 100,000 links | todo | search, graph | |
| C11 | A second look: work out what is still missing and search again from what was just found, three rounds at most | At least a quarter of the questions C10 missed are now found, and it stops when a round brings nothing new | todo | search, graph | |
| C12 | Reorder the best 50 with a small model that reads the question and the item together | The right item is first more often than without it and the whole search stays under 1.5 seconds, otherwise it is left out | blocked: needs a local model, parked 2026-12-28 | search | |
| C13 | Show the route behind every answer, and say so when there is nothing | Each answer lists the links it came through, and ten questions about things that aren't stored all get "not here" and no guess | todo | search, web | |

## Phase D: A library that looks after itself

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| D1 | Media storage that keeps each file once | The same file from three sources takes the space of one, and a damaged file is noticed and fetched again | todo | hub | |
| D2 | Download queue using yt-dlp and plain downloads, only for sources marked as allowed | A source without the mark is refused, the daily limit and quiet hours hold, and a restart carries on where it stopped | todo | hub | |
| D3 | Player for stored video, music and podcasts that remembers the position and keeps music going with the phone locked | 10 minutes of 1080p play over an 11 Mbit/s link without a stall, jumping takes under 2 seconds, and three songs in a row play on a locked iPhone, or it is written down that this needs a real app | partial 2026-12-28: films and songs play, jump and go on while moving around the app. Not tried on a locked iPhone | web | |
| D4 | Live radio and live streams as cards | Ten stations start within 3 seconds, and one that has ended says so | partial 2026-12-28: three stations play | web, hub | |
| D5 | Score how likely each download is to be watched | Replayed on the recorded history, it keeps more of what was later opened than simply keeping the newest | todo | ranking | |
| D6 | Replace the lowest scores when a type reaches its limit, through a 30-day bin | Filling the limit in a test never removes anything liked, and an item restored on day 29 plays | todo | hub | |
| D7 | Drop folder for films and songs the owner already has | A dropped file shows up in the library within a minute with its title, and is never replaced | done 2026-12-28: a film dropped in the folder was in the library with its title and year, converted for the phone. Uploads are never replaced | hub | |
| D11 | Upload a whole folder of films, series and songs from the browser, on the laptop or the phone | A 5 GB folder arrives with matching checksums after the connection is cut twice, it says how long it will take and refuses what doesn't fit, and one file at a time works on the phone | partial 2026-12-28: folders arrive whole, checked piece by piece, and carry on where they stopped. 5 GB and a real phone haven't been tried | web, hub | |
| D12 | Sort an upload by itself: films, series with seasons and episodes, albums, documents, chats, photos | 200 file names of the messy kind are put in the right place at least 190 times, and a wrong guess is fixed in two taps before or after sending | partial 2026-12-28: films, series, albums, documents, chats and photos are sorted. The 200-name check hasn't been done | hub, web | |
| D13 | Library pages: films, series with what comes next, albums, how much space is used, and remove with undo | A film, an episode and a song start in under 2 seconds on the private network, the next episode follows by itself, and formats the phone can't play are converted once | partial 2026-12-28: built, with remove and undo | web, hub | |
| D14 | The owner's own films, series and songs show up in the feed | They take at most two of the four liked places in every ten, never two in a row, any of them can be kept out, and songs join the mix | partial 2026-12-29: off unless it's switched on. New uploads stay out of the feed and the scroll page, and each work has a switch that lets it in. The limits have no test of their own | ranking, web | |
| D8 | Search what is said inside stored videos and podcasts, down to the minute | From 10 hours of English and Hindi audio, at least 16 of 20 remembered phrases land within 30 seconds of the right place | blocked: needs a local model, parked 2026-12-28 | search, hub | |
| D9 | Find pictures by describing them | At least 30 of 40 plain descriptions bring the right picture in the first ten | todo | search, hub | |
| D10 | Look after itself: weekly updates that are tested first, a message when something breaks, and a clean pause when the internet goes off | An update broken on purpose is rolled back by itself, a dead source or a full disk is reported within an hour, and a two-hour internet cut leaves no half-finished job and no false alarm | todo | hub, infra | |
| D15 | Ad and tracker blocking for every device on the private network, with Pi-hole and encrypted lookups behind it | A list of 20 ad and tracker addresses is refused and 20 normal sites still open on the phone and the laptop, lookups don't leave the hub on the plain DNS port, and with the hub off the devices still have internet | partial 2026-12-28: Pi-hole runs on the hub with encrypted lookups. 18 of 20 ad addresses were refused, the other two are the companies' own home pages, and 20 of 20 normal sites open. The laptop and the phone use it. With the hub off a second, encrypted ad-blocking service answers, tested with the hub off on the laptop but not yet on the phone | infra, hub | |
| D16 | Bookmarks: save any page from the browser or the phone's share button, with its text kept and searchable | A page saved from Chrome and one from the iPhone are found by a word that is only in their text, a browser's exported bookmarks come in with their folders, and all of it is in the locked part | partial 2026-12-29: saving, reading, search, folders and the import are built and tested. Not tried from a real iPhone | hub, web | |

## Phase E: Personal things, locked

### E.1 The lock in the app

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| E1 | Paired devices open while the board is in, and lock when it's pulled | Within 10 seconds of pulling the board every device is locked, and the hub has dropped its keys from memory | partial 2026-12-28: a disconnected board locks the hub within 5 seconds. Not tried with several devices open | security | |
| E2 | Two databases on the hub, a plain one for public things and an encrypted one for everything personal, including the history and likes collected since B1 | 20 known phrases put in beforehand can't be found anywhere in a raw copy of the disk, or the ones that can are explained in docs/security.md | partial 2026-12-28: tests find no known text of personal files or marks on the disk. The 20-phrase check hasn't been done | security | |
| E3 | A locked mode that still shows public content, without personal ranking | With the board out the feed still works, and nothing on screen or in the API shows a like, a note or any history | partial 2026-12-28: the feed works while locked and shows no likes or files | hub, web | |
| E4 | Set the real master password in the app | It opens everything with the board unplugged, and it doesn't appear in any log, file or crash report | partial 2026-12-28: the owner set it in the app. Opening everything with it after the board is unplugged hasn't been tried yet | security | owner |
| E5 | Decide if unlocking also needs a button press on the board or a face check on the phone | The choice and the reason are under Decisions, with steps added if it needs work | todo | security | owner |
| E6 | Post-quantum key exchange on the connection between all devices | Each pair of devices is shown to use it, and the app warns when one falls back to the older kind | todo | security | |

### E.2 Own files

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| E7 | Find the best way to get photos and videos off an iPhone without opening an app each time | Three ways tried on the real phone with 200 photos each, and the choice written down with what it can't do | todo | web | |
| E8 | One encrypted copy on the hub of what the phone and laptop make, and one on the laptop of what the hub makes | 1,000 files match by checksum, and removing one on a device leaves the other copy alone | todo | hub, security | |
| E9 | My things: photos by date, files and notes, with search | A photo from a known day and a phrase in a note are both found in under 10 seconds | todo | web | |
| E12 | Read what is inside every uploaded file: PDFs, Word, Excel and PowerPoint files, text and code, and the words in scans and photos | 50 mixed files are searchable down to the page, a scan in English and one in Hindi are found by a phrase in them, and a broken file is listed with the reason | partial 2026-12-28: PDFs, Office files, e-books and text are searchable by page. Words in scans are not read yet | hub, search | |
| E13 | Exported WhatsApp chats, from iPhone and Android, with their pictures and voice notes | A chat of 50,000 messages opens at any message in under a second, search finds a phrase with who said it and when, and uploading a newer export adds only what is new | partial 2026-12-28: iPhone and Android exports are read, and a newer export adds only what's new. Voice notes aren't turned into text | hub, web | |
| E10 | Deleting personal things, by hand only | A deleted item can come back for 30 days and is then gone from both copies, and tests show no job or MCP tool can delete one | partial 2026-12-28: 30 days in a bin, and no assistant tool deletes. There is one copy, not two | hub, security | |
| E11 | Restore drill onto a clean machine from the copies and the master password | Someone follows the written steps without help and every checksum matches | todo | security | owner |

## Phase F: It learns by itself

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| F1 | Nightly look at the map: groups, what bridges two groups, and who the liked sources keep pointing to | Runs in under 30 minutes and 1 GB of memory on the hub, and each finding comes with its evidence | todo | graph | |
| F2 | Check that a pattern is real before showing it | The same search runs on shuffled history, and only patterns stronger than the shuffled ones are shown | todo | graph | |
| F3 | Found sources get a two-week trial | A source nobody opens leaves by itself, one that's opened stays, and both are listed with the numbers | todo | ranking | |
| F4 | Try ranking changes on past history before using them, with undo in one tap | A change made worse on purpose is rejected by the replay, and undo brings back the same feed as before | todo | ranking | |
| F5 | MCP server for reading: search, neighbours, paths, groups and gaps | Two different MCP clients answer ten set questions with links to the items, and there is no tool that writes | partial 2026-12-29: 30 tools read the feed, the map with its groups, gaps and routes, the sources, the library, bookmarks, playlists and goals. Only one client has been used. There are tools that write now, see the decision of 2026-12-29 | mcp | |
| F6 | MCP suggestions for links, sources and ranking changes | A suggestion changes nothing until it is approved or passes its trial, and one without evidence is refused | partial 2026-12-29: replaced by the decision of 2026-12-29. 19 tools change things right away, every change is written down and one tap takes it back. Ten changes were made and undone on a copy | mcp | |
| F7 | Keep history, likes, notes and closed files away from MCP clients | 20 attempts to get at them fail, including instructions hidden inside a saved web page, and every file that was read is in a log | partial 2026-12-29: history, likes, notes and goals have one switch, uploads another with one for each file, and tests hold both. Every read is logged. The 20 attempts haven't been made | mcp, security | |
| F11 | Everything uploaded can be read over MCP: library, documents by page, chats by date and person | Claude Code answers ten questions from uploaded files with the page or message each answer came from, a file with its switch off or a locked vault gives nothing, and every read is in a log | partial 2026-12-28: everything uploaded can be read with its page or message, and every read is logged. The ten questions haven't been asked | mcp, search | |
| F8 | Patterns in personal things with a small model on the hub's own graphics card | It finds a planted pattern with the network cable out | blocked: needs a local model, parked 2026-12-28 | graph, security | |
| F9 | A weekly page on what it learned: niches kept, sources added and dropped, what changed in the ranking | Four weeks of pages exist and their numbers match the database | todo | web | |
| F10 | Answer wide questions, like what is new on one side of the map this month, from nightly summaries of its groups | Ten wide questions get answers where every sentence links to the items behind it | todo | search, graph | |

## Phase G: Friends

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| G1 | Ask two friends what would make them use it | Their answers are written down without names, and the steps below are changed to fit | todo | chat | owner |
| G2 | Choose an existing, reviewed protocol for encrypted chat with post-quantum keys, trying SimpleX with our own relay first | The choice, the library and what was turned down are written down, and we don't invent our own | todo | chat, security | |
| G3 | One-to-one chat with text, photos and voice notes, keys only on the phones | Messages sent while a phone is off arrive later, and the hub's database holds nothing readable | todo | chat | |
| G4 | Invite and remove a friend | An invite works once and expires, and a removed friend can't read or send anything new | todo | chat, security | |
| G5 | Send a card from the feed into a chat | It opens on the friend's phone, and nothing about the owner's likes or history goes with it | todo | chat, web | |
| G6 | Someone else reviews the security before more people join | Their findings are fixed or listed in docs/security.md | todo | security | owner |
| G7 | A public address where friends can look at the feed and the map without an account | It opens from outside the private network, every request that isn't on its list is refused, nothing about the owner's likes, history or files is in any answer, and one switch closes it | done 2026-12-28: opened through the public internet on phone and desktop sizes, personal requests answer 404, TestVisitorsOnlySeeWhatIsOpen covers the rest, and the switch is on the Home lab page | web, security | |

## Phase H: Its own goals, and a voice

### H.1 Goals

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| H13 | Connect the owner's AI subscription, signed in by the owner on the hub | It does 30 planning tasks and 50 questions with the right answers counted, stops at its nightly cap and when the plan's limit is near, sends no personal item, and the login shows up in no log, file or commit of ours | partial 2026-12-28: signed in by the owner on the hub, and it reads every new thing before it may show, 40 at a time and at most 60 questions a day. The 30 tasks and 50 questions haven't been run | mind, security | owner |
| H1 | Pick the small model that does the thinking on the hub's 4 GB card | Three models get the same 30 planning tasks and 50 questions, with right answers, speed and memory written down, and what none of them can do is listed | dropped 2026-12-28: the thinking moved to the owner's AI subscription, see H13 | mind | |
| H2 | Purposes and limits in plain words, written by the owner | They load from one file only the owner can change, and a goal that fits no purpose is refused | todo | mind | owner |
| H3 | Goals it sets itself, from gaps in the map, guesses about the owner and its own bad numbers | In a week it comes up with at least five different ones, each with a reason, its evidence, a finish line and a limit on time, downloads and disk | todo | mind, graph | |
| H4 | Missions from the owner in one sentence | Ten sentences each become a goal with a finish line, and it asks back when a sentence is unclear | todo | mind | |
| H5 | Work on a goal over several days: plan, try, check, drop dead ends | A planted goal with a known answer is finished over three nights with a power cut in the middle, and an impossible one is given up with a reason | todo | mind | |
| H6 | Guesses about the owner, tested with a few cards | Each guess ends as yes, no or unclear within ten cards, the feed stays at 40/40/20 meanwhile, and wrong guesses planted on purpose get dropped | todo | mind, ranking | |
| H7 | Hard limits and one off switch | 20 attempts to go past them are refused and logged (more disk, a new purpose, personal things, the lock, its own code, higher limits), and the switch stops everything within 5 seconds and stays off after a restart | todo | mind, security | |
| H8 | A page with what it is working on, why, and what came of it | Any goal can be paused or stopped there, and the page matches the log | partial 2026-12-28: the page is there, with stop for each goal | web | |

### H.2 Talking

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| H9 | Chat with it in the app, answered from the library and the map | At least 40 of 50 written questions are right with a link to the items, the rest get "I don't know", and no answer names an item that isn't there | todo | mind, web | |
| H10 | Talk to it: hold to speak, and it answers aloud, in English, Hindi or both mixed | At least 18 of 20 spoken sentences are understood, the answer starts within 3 seconds, and no audio leaves the hub and the phone | todo | mind, web | |
| H11 | A morning brief of about a minute, to read or hear: what it found, which goals ended, what it changed about itself | 14 mornings in a row have one, everything in it links to its evidence, and an empty day is one line | todo | mind | |
| H12 | It remembers conversations, and may speak first at most once a day | It can refer to yesterday's talk, remembers none of it with the board out, and stays quiet at night and when muted | todo | mind, security | |
