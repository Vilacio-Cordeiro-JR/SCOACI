/* Service worker do SCOACI (PWA).
 * Segurança: NUNCA guarda /app (telas internas) nem /api (dados) — só a casca pública e arquivos estáticos.
 * Sem rede: mostra offline.html.
 * Avisos no aparelho (Web Push): mostra a notificação do sistema mesmo com o site fechado. */
const VERSAO = 'scoaci-v3';
const ESTATICOS = ['/offline.html', '/manifest.webmanifest', '/icones/icone-192.png', '/icones/icone-512.png', '/icones/logo.svg', '/icones/favicon.svg'];

self.addEventListener('install', (e) => {
  e.waitUntil(caches.open(VERSAO).then((c) => c.addAll(ESTATICOS)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (e) => {
  e.waitUntil(caches.keys().then((ks) => Promise.all(ks.filter((k) => k !== VERSAO).map((k) => caches.delete(k)))).then(() => self.clients.claim()));
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || url.origin !== location.origin) return;
  if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/app') || url.pathname.startsWith('/interno/')) return; // sempre rede
  if (ESTATICOS.includes(url.pathname)) {
    e.respondWith(caches.match(e.request).then((r) => r || fetch(e.request)));
    return;
  }
  if (e.request.mode === 'navigate') {
    e.respondWith(fetch(e.request).catch(() => caches.match('/offline.html')));
  }
});

/* ------------------------------ avisos no aparelho ------------------------------ */
self.addEventListener('push', (e) => {
  let d = {};
  try { d = e.data ? e.data.json() : {}; } catch (err) { d = { titulo: 'SCOACI', corpo: e.data ? e.data.text() : '' }; }
  const titulo = d.titulo || 'SCOACI';
  e.waitUntil(self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((cs) => {
    // Site aberto e em primeiro plano: o próprio site mostra o aviso (toast) na hora, sem notificação duplicada.
    const visivel = cs.find((c) => c.visibilityState === 'visible' && c.focused && new URL(c.url).pathname.startsWith('/app'));
    if (visivel) { visivel.postMessage({ scoaci: 'push', tipo: d.tipo || '' }); return; }
    cs.forEach((c) => c.postMessage({ scoaci: 'push', tipo: d.tipo || '' }));
    return self.registration.showNotification(titulo, {
      body: d.corpo || '',
      tag: d.tag || undefined,
      icon: '/icones/icone-192.png',
      badge: '/icones/icone-192.png',
      lang: 'pt-BR',
      data: { url: d.url || '/app', tipo: d.tipo || '' }
    });
  }));
});

self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  const alvo = (e.notification.data && e.notification.data.url) || '/app';
  e.waitUntil(self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((cs) => {
    const aberto = cs.find((c) => new URL(c.url).pathname.startsWith('/app'));
    if (aberto) { aberto.postMessage({ scoaci: 'abrirSino' }); return aberto.focus(); }
    return self.clients.openWindow(alvo);
  }));
});

// O navegador trocou a inscrição (raro): avisa o site aberto para reenviar ao servidor no próximo acesso.
self.addEventListener('pushsubscriptionchange', () => {
  self.clients.matchAll({ type: 'window' }).then((cs) => cs.forEach((c) => c.postMessage({ scoaci: 'reinscrever' })));
});
