# Nexus: plan

A private internet for one person. One feed for articles, videos, films, songs, podcasts, images and live radio, a map of how all of it is connected, and your own files beside it. It runs on an old laptop at home, works from a phone and another laptop over a private network, and the personal part is locked by an FPGA board you can hold in your hand. Finished means one person uses it every day instead of the usual apps, and the hub's disk gives away nothing personal without the board or the master password.

Written 2026-12-28. Nothing is built yet. Nexus is a working name.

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

A, B and C together are the first version.

## Where it stands on 2026-12-28

Planned, nothing started. A and B can run side by side because they don't share any code yet.

## Phase A: The board opens a file

The riskiest technical part, so it goes first. If it doesn't fit on the board, the lock needs a different design and it's better to know now.

### A.1 Groundwork

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A1 | Repository layout and CI: hub, web, board and docs folders, build and tests on every push | CI passes on main, and a test broken on purpose makes it fail | todo | infra | |
| A2 | Write down what the lock protects against and what it doesn't | docs/security.md lists each attacker (stolen disk, stolen board, both together, hub taken over with the board plugged in) with what they get, and every claim names its test or says untested | todo | security | |
| A3 | File format for locked files: a random key per file, encrypted in chunks, the key wrapped with ML-KEM-768 and X25519 together | The official ML-KEM vectors pass, and changing, swapping, dropping or cutting off any chunk is refused in tests | todo | security | |

### A.2 On the board

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A4 | ML-KEM-768 unwrapping on a small RISC-V core on the FPGA, plain C first and no custom hardware yet | It meets timing, the space used is written down, and every official decapsulation vector passes over USB on the real board | todo | board | |
| A5 | Serial protocol between hub and board with lengths, checksums and timeouts | 10,000 random and broken frames don't hang the board, and pulling the cable in the middle of a request recovers after plugging it back in | todo | board | |
| A6 | Where the board keeps its key, and how the key gets there once | No serial command returns the key, and docs/security.md records what came out when we tried to read it through the programming port, since that port shares the same USB cable | todo | board, security | |

### A.3 Put together

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| A7 | Lock one file on the hub and open it with the board | Opens in under a second in 100 of 100 runs, and fails in 100 of 100 runs with the board unplugged or holding a different key | todo | security | |
| A8 | Master password as the second way in, with guessing made slow by Argon2id | It opens the file with no board, one guess costs at least half a second and 256 MB on the hub, and after a password change the old one fails without encrypting the files again | todo | security | |

## Phase B: A feed worth opening

The riskiest human part. If it isn't opened every day, nothing after this matters.

### B.1 Sources

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| B1 | Database for items, sources and what was done with each item, with timestamped migrations | Migrations apply to an empty database and roll back cleanly, and the same item from two sources is stored once | todo | hub | |
| B2 | Fetchers for RSS and Atom, podcasts, video channel feeds, GitHub releases and arXiv | 20 real sources run for 48 hours with no duplicates, unchanged feeds aren't downloaded again where the server supports it, and a dead source backs off and shows as failing | todo | hub | |
| B3 | Article reader that turns a page into clean text and pictures | 30 pages from different sites are readable, and a test page full of scripts and trackers makes no request to anyone else | todo | hub, web | |
| B4 | Cards for shows, films and songs that live in another app | 20 titles open in the right place on the phone, and nothing copy-protected is stored | todo | web | |
| B5 | First sources and favourites, kept in a file outside the repository | The file loads, an example with made-up entries is in the repo, and a check fails the build if the real one is ever added | todo | hub | owner |

### B.2 The feed

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| B6 | Sign-in with a passkey, reachable only on the private network | A device that was never paired is refused, too many wrong tries get a 429, and the port doesn't answer from the public internet | todo | hub, security | |
| B7 | The feed on phone and laptop, with cards for articles, videos, songs, podcasts and pictures | 500 cards scroll at 60 fps on the phone, and loading, empty, offline and failed all have a designed screen | todo | web | |
| B8 | Like, skip, save and finished, each with undo | Each one changes the next cards, undo puts them back, and all of it survives a restart of the hub | todo | hub, web | |
| B9 | The 40/40/20 mix | In 1,000 simulated cards every ten hold 4, 4 and 2, and with one pool empty it shows fewer cards and doesn't fill up from another | todo | ranking | |
| B10 | Close surprises with a "because you like" line | In a sample of 50, each one has a real stored link to something liked and none was shown before | todo | ranking | |
| B11 | New niches and content types, one new thing at a time: a new niche in a familiar format, or a new format on a familiar topic | Never two in a row from the same field, "keep" gives the niche a week in the feed before it stays or goes, and "not now" keeps it away for 30 days | todo | ranking | |
| B12 | Offline copies on phone and laptop | With the hub switched off the last 200 cards still open, and likes made offline arrive after it comes back | todo | web | |
| B13 | One week of real use | Seven days of opens, likes and skips are recorded and compared with the gate | todo | ranking | owner |

## Phase C: The map

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| C1 | People, works, topics, places and groups, and the links between them, filled from open data like Wikidata and MusicBrainz | Every link has a source and a date, and a query for links without one returns nothing | todo | graph | |
| C2 | Match names in articles and videos to the right person or thing | At least 90% right on 200 mentions checked by hand, and unsure ones are left unlinked | todo | graph | |
| C3 | Tap anything and see everything connected to it | Opens in under 300 ms on the phone with 100,000 links stored | todo | graph, web | |
| C4 | Find how two things are connected | The shortest path comes back with its evidence in under a second on 100,000 links, and it says so when there isn't one | todo | graph | |
| C5 | A map you can move around in on a phone | A busy topic shows at most 40 names with a way to see more, labels don't overlap, and it pans at 60 fps | todo | web | |
| C6 | Search over everything, by words and by meaning, with a small model on the hub | For 50 questions written beforehand the right item is in the first five at least 40 times, in under 300 ms | todo | hub | |
| C7 | Pick close surprises from the map | Over two weeks the share liked is at least as good as in B13 | todo | ranking, graph | |

## Phase D: A library that looks after itself

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| D1 | Media storage that keeps each file once | The same file from three sources takes the space of one, and a damaged file is noticed and fetched again | todo | hub | |
| D2 | Download queue using yt-dlp and plain downloads, only for sources marked as allowed | A source without the mark is refused, the daily limit and quiet hours hold, and a restart carries on where it stopped | todo | hub | |
| D3 | Player for video, music and podcasts that remembers the position | 10 minutes of 1080p play over an 11 Mbit/s link without a stall, and jumping takes under 2 seconds | todo | web | |
| D4 | Live radio and live streams as cards | Ten stations start within 3 seconds, and one that has ended says so | todo | web, hub | |
| D5 | Score how likely each download is to be watched | Replayed on the recorded history, it keeps more of what was later opened than simply keeping the newest | todo | ranking | |
| D6 | Replace the lowest scores when a type reaches its limit, through a 30-day bin | Filling the limit in a test never removes anything liked, and an item restored on day 29 plays | todo | hub | |
| D7 | Drop folder for films and songs the owner already has | A dropped file shows up in the library within a minute with its title, and is never replaced | todo | hub | |

## Phase E: Personal things, locked

### E.1 The lock in the app

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| E1 | Paired devices open while the board is in, and lock when it's pulled | Within 10 seconds of pulling the board every device is locked, and the hub has dropped its keys from memory | todo | security | |
| E2 | Encrypt everything personal on the hub, including the history and likes collected since B1 | 20 known phrases put in beforehand can't be found anywhere in a raw copy of the disk, or the ones that can are explained in docs/security.md | todo | security | |
| E3 | A locked mode that still shows public content, without personal ranking | With the board out the feed still works, and nothing on screen or in the API shows a like, a note or any history | todo | hub, web | |
| E4 | Set the real master password in the app | It opens everything with the board unplugged, and it doesn't appear in any log, file or crash report | todo | security | owner |
| E5 | Decide if unlocking also needs a button press on the board or a face check on the phone | The choice and the reason are under Decisions, with steps added if it needs work | todo | security | owner |
| E6 | Post-quantum key exchange on the connection between all devices | Each pair of devices is shown to use it, and the app warns when one falls back to the older kind | todo | security | |

### E.2 Own files

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| E7 | Find the best way to get photos and videos off an iPhone without opening an app each time | Three ways tried on the real phone with 200 photos each, and the choice written down with what it can't do | todo | web | |
| E8 | One encrypted copy on the hub of what the phone and laptop make, and one on the laptop of what the hub makes | 1,000 files match by checksum, and removing one on a device leaves the other copy alone | todo | hub, security | |
| E9 | My things: photos by date, files and notes, with search | A photo from a known day and a phrase in a note are both found in under 10 seconds | todo | web | |
| E10 | Deleting personal things, by hand only | A deleted item can come back for 30 days and is then gone from both copies, and tests show no job or MCP tool can delete one | todo | hub, security | |
| E11 | Restore drill onto a clean machine from the copies and the master password | Someone follows the written steps without help and every checksum matches | todo | security | owner |

## Phase F: It learns by itself

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| F1 | Nightly look at the map: groups, what bridges two groups, and who the liked sources keep pointing to | Runs in under 30 minutes and 1 GB of memory on the hub, and each finding comes with its evidence | todo | graph | |
| F2 | Check that a pattern is real before showing it | The same search runs on shuffled history, and only patterns stronger than the shuffled ones are shown | todo | graph | |
| F3 | Found sources get a two-week trial | A source nobody opens leaves by itself, one that's opened stays, and both are listed with the numbers | todo | ranking | |
| F4 | Try ranking changes on past history before using them, with undo in one tap | A change made worse on purpose is rejected by the replay, and undo brings back the same feed as before | todo | ranking | |
| F5 | MCP server for reading: search, neighbours, paths, groups and gaps | Two different MCP clients answer ten set questions with links to the items, and there is no tool that writes | todo | mcp | |
| F6 | MCP suggestions for links, sources and ranking changes | A suggestion changes nothing until it is approved or passes its trial, and one without evidence is refused | todo | mcp | |
| F7 | Keep personal things away from MCP clients unless one item is allowed | 20 attempts to get at them fail, including instructions hidden inside a saved web page, and every allowed item is in a log | todo | mcp, security | |
| F8 | Patterns in personal things with a small model on the hub's own graphics card | It finds a planted pattern with the network cable out | todo | graph, security | |
| F9 | A weekly page on what it learned: niches kept, sources added and dropped, what changed in the ranking | Four weeks of pages exist and their numbers match the database | todo | web | |

## Phase G: Friends

| Step | What | Done when | Status | Area | Owner |
|---|---|---|---|---|---|
| G1 | Ask two friends what would make them use it | Their answers are written down without names, and the steps below are changed to fit | todo | chat | owner |
| G2 | Choose an existing, reviewed protocol for encrypted chat with post-quantum keys | The choice, the library and what was turned down are written down, and we don't invent our own | todo | chat, security | |
| G3 | One-to-one chat with text, photos and voice notes, keys only on the phones | Messages sent while a phone is off arrive later, and the hub's database holds nothing readable | todo | chat | |
| G4 | Invite and remove a friend | An invite works once and expires, and a removed friend can't read or send anything new | todo | chat, security | |
| G5 | Send a card from the feed into a chat | It opens on the friend's phone, and nothing about the owner's likes or history goes with it | todo | chat, web | |
| G6 | Someone else reviews the security before more people join | Their findings are fixed or listed in docs/security.md | todo | security | owner |
