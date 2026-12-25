/* global self, caches */
// Change this file only under a new name: browsers and proxies keep it.
//
// Pages from before the panel hid its API call addresses that answer 404 now.
// A browser with such a page in its cache would show errors until somebody
// finds the refresh button, so this one update does not wait for it. Later
// updates ask first again (src/main.tsx).
const MARK = "qz-gateway-pages";
/** In the cache MARK from the first try on until the pages are replaced. */
const TODO = "/replace-old-pages";

self.addEventListener("install", (event) => {
  event.waitUntil(
    (async () => {
      const known = await caches.has(MARK);
      const mark = await caches.open(MARK);

      // Replaced already. When it is still to do, an earlier try broke off:
      // a file did not arrive, or the browser was closed.
      if (known && !(await mark.match(TODO))) return;
      if (!self.registration.active) return; // the first visit
      await mark.put(TODO, new Response("1"));
      await self.skipWaiting();
      // The new pages are put into the cache one file after the other, which
      // takes a minute over a slow line. Loading them side by side first
      // leaves them in the browser's own cache for that.
      const list = await (await fetch("/sw.js")).text();
      const files = [...list.matchAll(/url:"(assets\/[^"]+)"/g)];

      await Promise.all(files.map((f) => fetch(`/${f[1]}`).catch(() => {})));
    })(),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      const mark = await caches.open(MARK);

      if (!(await mark.delete(TODO))) return;
      await self.clients.claim();
      const pages = await self.clients.matchAll({ type: "window" });

      // Not awaited: the new page comes from this worker, which serves nothing
      // before it is active.
      for (const page of pages) page.navigate(page.url).catch(() => {});
    })(),
  );
});
