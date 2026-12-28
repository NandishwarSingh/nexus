# What the lock protects, and what it doesn't

Written for whoever has to trust it. Each claim says how it was checked. "Not tested" means exactly that.

## What is locked

Likes, saves, history, where you stopped in a video, notes, talks, interests, uploaded documents and exported chats. They live in one encrypted database (`vault/personal-*.db`, Adiantum) and in separate files in the [age](https://age-encryption.org) format with its hybrid keys, ML-KEM-768 together with X25519.

Not locked, on purpose: everything that came from public sources, the map, and your own films, series and songs. Whoever has the disk can see those.

One random secret opens everything. It is only stored wrapped (XChaCha20-Poly1305), once for each way in:

- the master password, stretched with Argon2id. One guess takes about half a second and 256 MB on the hub
- the board, if one is set up. The hub keeps an ML-KEM-768 capsule, and only the board's private key turns it back into the wrapping key

Until a master password is chosen the wrapping key lies in `vault/setup.key` beside the data, so nothing is protected yet. The app says so. Choosing a password moves the database to a new key and removes the old one.

## Who gets what

| Someone with | gets |
|---|---|
| the disk, or a copy of it | public things, films and songs, file sizes and dates, and which public items were saved (see below). Nothing else without the password. Tested: `TestNothingReadableOnDisk` and `TestPersonalFilesNeverLieOpenOnTheDisk` look for known text in every file |
| the board alone | nothing to open. The key can probably be read out of its flash, see below. Not tested |
| the disk and the board | everything. The board has no PIN, so plugging it in is enough. Tested on the real board |
| the laptop, running, with the board in it | everything. Take the board with you, or lock by hand. Tested: `TestTheBoardIsTheEverydayKey`, and on the real board |
| the running hub, taken over while it's open | everything that is open, and the secret itself, from memory. Not tested |
| the running hub, taken over while it's locked | what is on the disk, and whatever the owner types or opens later. Not tested |
| the network | nothing. The hub listens on loopback and is reached through Tailscale over HTTPS, and it checks the owner's Tailscale login on every request. Tested: `TestWhoGetsIn` |
| another account or program on the hub itself | in, while it's open. The owner's login arrives as a header from Tailscale's own proxy, and a program on the same machine can write that header too. Don't share the hub with people you don't trust. Not tested, it follows from the design |
| another device in the same Tailscale network | nothing, if it's signed in as someone else or on the deny list. Tested from a denied server, with and without forged headers |
| the public address for friends, if it's switched on | the feed, the map, topics, and what is in them: the list of topics is there for anyone with the link. Not topics marked private, likes, history, notes, links the owner added, own films and songs, files, chats, the lock, the assistant or anything about the machine. It is a separate server with its own short list of requests it answers, and everything else doesn't exist there. Tested: `TestVisitorsOnlySeeWhatIsOpen`, and from the public internet |
| a web page open in the owner's browser | nothing. Requests from other sites are refused, and the policy lets pages run only our own scripts and YouTube's player. Tested: `TestAnotherSiteCantChangeAnything` |
| an uploaded HTML file | nothing. It is shown in a sandbox without scripts. Tested: `TestAnUploadedPageCantRun` |
| an assistant connected over MCP | public things. Uploads whose switch is on, and with a second switch likes, history, notes, goals, bookmarks and playlists, all only while the vault is open. With a third switch it can change things, and each change is written down and can be undone. It can't delete a file, open the lock or see the password. Every read is logged. Tested: `TestWhatAssistantsMayRead`, `TestToolsAreSafeAndAnnotated` |
| your own Claude, when it's signed in on the hub | titles and short descriptions of what's in the feed, and while the vault is open the titles you liked, saved, opened and skipped, your topics and your goals. Never files, chats, notes, bookmarks or topics marked private. One switch turns it off. Tested: `TestTheBrainSendsOnlyWhatTheOwnerDid` |

What an assistant reads leaves the house and goes to the company behind it. Exported chats hold other people's words too, so think before leaving that switch on.

## Known gaps

- The list of topics and sources, with the short reason each one is followed, is public in this design. It says a fair bit about the owner.
- `items.kept` in the public database says which public items were saved, so they survive the clean-up. Someone with the disk can see those.
- A personal upload over 300 MB waits on the disk unencrypted until it has all arrived. Smaller ones wait in memory.
- Deleted plain files are removed, not overwritten. On an SSD overwriting promises nothing anyway. The disk under the hub isn't encrypted as a whole.
- After five wrong passwords in a row there is a wait that doubles. That slows someone at the app. Someone with the disk is only slowed by Argon2id, so the length of the password decides.
- Forgetting the password with no board set up loses everything that is locked. There is no way around it.

## The board

The board answers four things: who are you, your public key, open this capsule, and nothing else. A program that also runs test vectors exists for testing, and the hub refuses a board that runs it or holds the public test key.

- The private key is a 64-byte seed inside the design in the board's flash. This chip can encrypt its flash contents, but that needs a key burnt in for good, and it isn't done here. So someone who has the board in hand can read the flash and get the seed. Treat a lost board like a lost key: drop it in the app, which makes it useless for this vault.
- Programming goes through the same USB cable. Someone with root on the hub can replace the board's program or read the flash.
- `board/scripts/seal.sh` makes the seed in memory, puts it into the design, writes it to the board and wipes it, so the hub's disk doesn't get a copy.
- At every start the board checks its own program and seed against a CRC. If anything is damaged it stays silent, so it can't give a wrong key. Tested in simulation by changing one word of each.
- The ML-KEM code is [mlkem-native](https://github.com/pq-code-package/mlkem-native) in portable C on a PicoRV32. It has no branches on secrets by design, but nobody measured this chip's power use or timing for leaks. Not tested.

## Reporting a problem

Open an issue. If it would let someone in, use GitHub's private vulnerability report on this repository instead.
