/* Keeps the app itself and the pictures it has shown on the phone, so it opens at once and with no network.
 * Nothing personal is kept here: answers from the hub are never stored by this file. */
const SHELL = "shell-__MARK__", PICS = "pictures-1", FEED = "feed-1", STUDY = "study-1";
const FILES = __FILES__;
const MOST = 500;

addEventListener("install", (e) => e.waitUntil(caches.open(SHELL).then((c) => c.addAll(FILES)).then(() => skipWaiting())));
addEventListener("activate", (e) => e.waitUntil((async () => {
  for (const k of await caches.keys()) if (k !== SHELL && k !== PICS && k !== FEED && k !== STUDY) await caches.delete(k);
  await clients.claim();
})()));

async function picture(req) {
  const c = await caches.open(PICS);
  const had = await c.match(req);
  if (had) return had;
  const res = await fetch(req);
  if (res.ok && res.status === 200) {
    await c.put(req, res.clone());
    const keys = await c.keys();
    if (keys.length > MOST) await Promise.all(keys.slice(0, keys.length - MOST).map((k) => c.delete(k)));
  }
  return res;
}

/* The drawings of the study posts have a new address whenever they change, and only the last ones are kept. */
async function drawing(req) {
  const c = await caches.open(STUDY);
  const had = await c.match(req);
  if (had) return had;
  const res = await fetch(req);
  if (res.ok) {
    const path = new URL(req.url).pathname;
    for (const k of await c.keys()) if (new URL(k.url).pathname === path) await c.delete(k);
    await c.put(req, res.clone());
  }
  return res;
}

addEventListener("fetch", (e) => {
  const u = new URL(e.request.url);
  if (e.request.method !== "GET" || u.origin !== location.origin) return;
  if (u.pathname.startsWith("/img/")) return e.respondWith(picture(e.request));
  if (u.pathname.startsWith("/study/")) return e.respondWith(drawing(e.request));
  if (u.pathname.startsWith("/assets/") || u.pathname.startsWith("/icons/") || u.pathname === "/favicon.svg") return e.respondWith(caches.match(e.request).then((r) => r ?? fetch(e.request)));
  // The page always comes from the phone, so opening the app never waits for the network. A new build
  // comes in behind it and takes over the next time the app is put away.
  if (e.request.mode === "navigate" && !/^\/(api|copy|file|media|art|radio|mcp)(\/|$)/.test(u.pathname)) {
    e.respondWith(caches.open(SHELL).then((c) => c.match("/")).then((r) => r ?? fetch(e.request)));
  }
});
