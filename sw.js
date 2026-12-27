/* Service worker gabungan Kalkulator + Print Resi + Cek Orderan. Naikkan nomor CACHE kalau file aplikasi diganti. */
const CACHE = "paket-jajan-v110";
const FILES = ["./", "./index.html", "./resi.html", "./cek.html", "./gaji.html", "./cari.html", "./suara.js", "./print.html", "./tema.css", "./manifest.json", "./icon-192.png", "./icon-512.png", "./icon-maskable-512.png", "./apple-touch-icon.png", "./xlsx.js", "./nama.js"];

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(FILES)).then(() => self.skipWaiting()));
});
self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys().then((ks) => Promise.all(ks.filter((k) => k !== CACHE).map((k) => caches.delete(k)))).then(() => self.clients.claim()));
});
self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.protocol !== "http:" && url.protocol !== "https:") return;
  if (url.hostname === "script.google.com" || url.hostname.endsWith("googleusercontent.com")) return;   // permintaan ke Apps Script tidak disentuh
  if (url.origin === self.location.origin) {
    // File aplikasi sendiri: ambil terbaru dari jaringan, kalau offline pakai simpanan
    e.respondWith(fetch(req).then((res) => {
      if (res.ok) { const cp = res.clone(); caches.open(CACHE).then((c) => c.put(req, cp)); }
      return res;
    }).catch(() => caches.match(req).then((r) => r || caches.match("./index.html"))));
    return;
  }
  // Library dari CDN (pdf.js, pdf-lib, font): pakai simpanan dulu, perbarui diam-diam
  e.respondWith(caches.open(CACHE).then(async (c) => {
    const hit = await c.match(req);
    const net = fetch(req).then((r) => { if (r && (r.ok || r.type === "opaque")) c.put(req, r.clone()); return r; }).catch(() => hit);
    return hit || net;
  }));
});
