// The way to a customer: distance, time and a map in the ticket, and the time on the road.
import * as c from './core.js';
const { html, icon, api, state, can, field, input, select, check, dialog, toast, oops, hours } = c;

const kilometers = (m) => `${(m / 1000).toLocaleString('de-DE', { maximumFractionDigits: m < 10000 ? 1 : 0 })} km`;
const long = (minutes) => minutes < 60 ? `${minutes} Min.` : `${Math.floor(minutes / 60)} Std. ${minutes % 60} Min.`;
/** Opens the navigation of the device; the address goes there only on this click. */
export const navigation = (address) => (/iPhone|iPad|Macintosh/.test(navigator.userAgent) ? 'https://maps.apple.com/?dirflg=d&daddr=' : 'https://www.google.com/maps/dir/?api=1&travelmode=driving&destination=') + encodeURIComponent(address);

// --- map ---

const size = 256, world = (z) => size * 2 ** z;
const flat = ([lon, lat], z) => { const s = Math.sin(lat * Math.PI / 180); return [(lon + 180) / 360 * world(z), (0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI)) * world(z)]; };

/** Draws a way into el: pictures of OpenStreetMap below, the line above. Nothing to move, a click makes it larger. */
export function drawMap(el, line, tiles) {
  const width = el.clientWidth, height = el.clientHeight, room = 28;
  if (!width || !line.length) return;
  let z = 17, points;
  for (; z > 3; z--) {
    points = line.map((p) => flat(p, z));
    const [xs, ys] = [0, 1].map((i) => points.map((p) => p[i]));
    if (Math.max(...xs) - Math.min(...xs) <= width - 2 * room && Math.max(...ys) - Math.min(...ys) <= height - 2 * room) break;
  }
  const middle = (i) => { const v = points.map((p) => p[i]); return (Math.max(...v) + Math.min(...v)) / 2; };
  const left = middle(0) - width / 2, top = middle(1) - height / 2, at = (p) => [(p[0] - left).toFixed(1), (p[1] - top).toFixed(1)];
  const parts = [];
  if (tiles) for (let x = Math.floor(left / size); x * size < left + width; x++) for (let y = Math.max(0, Math.floor(top / size)); y * size < top + height && y < 2 ** z; y++) {
    const n = 2 ** z;
    parts.push(html`<img src="https://tile.openstreetmap.org/${z}/${(x % n + n) % n}/${y}.png" alt="" width="${size}" height="${size}" referrerpolicy="strict-origin-when-cross-origin" style="left: ${Math.round(x * size - left)}px; top: ${Math.round(y * size - top)}px">`);
  }
  const [a, b] = [points[0], points.at(-1)].map(at);
  el.innerHTML = html`${parts}<svg viewBox="0 0 ${width} ${height}" aria-hidden="true"><polyline class="tk-way__edge" points="${points.map((p) => at(p).join(',')).join(' ')}"/><polyline points="${points.map((p) => at(p).join(',')).join(' ')}"/><circle cx="${a[0]}" cy="${a[1]}" r="6"/><circle class="tk-way__end" cx="${b[0]}" cy="${b[1]}" r="8"/></svg>
    ${tiles ? html`<small class="tk-way__by">© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> contributors</small>` : ''}`;
}
const thanks = (kind) => kind === 'osm' ? html`<p class="pk-help">Daten © <a class="pk-link" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>-Mitwirkende (ODbL), Weg von <a class="pk-link" href="https://routing.openstreetmap.de/about.html" target="_blank" rel="noopener">FOSSGIS e. V.</a> · <a class="pk-link" href="https://www.openstreetmap.org/fixthemap" target="_blank" rel="noopener">Fehler in der Karte melden</a></p>` : html`<p class="pk-help">© <a class="pk-link" href="https://openrouteservice.org" target="_blank" rel="noopener">openrouteservice</a> by HeiGIT | Data from <a class="pk-link" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a></p>`;

// --- on the road ---

let trip = null;
export const tripNow = () => trip;
export async function loadTrip() { trip = await api('GET', '/trip'); return trip; }
const since = () => Math.max(1, Math.round((Date.now() / 1000 - trip.start) / 60));
export const tripLine = () => trip ? html`<li class="tk-watch tk-watch--on"><a href="/tickets/${trip.ticket_id}"><b>${trip.customer || trip.title}</b><small>${trip.number}, seit ${c.when(trip.start).split(', ')[1]}, ${long(since())}</small></a><button type="button" class="pk-iconbtn tk-watch__do" data-arrived aria-label="Angekommen" data-pk-tip="Angekommen">${icon('check')}</button></li>` : '';

async function setOff(ticket) {
  await api('POST', `/tickets/${ticket}/trip`);
  toast('Gute Fahrt! Tipp auf „Angekommen“, wenn du da bist.');
  document.dispatchEvent(new Event('tk-watches'));
}

/** Ends the way: its time is recorded, and the work may begin. */
async function arrived(meters) {
  const now = trip, services = (await api('GET', '/services')).filter((s) => !s.archived), at = (s) => new Date(s * 1000).toTimeString().slice(0, 5), minutes = since();
  const road = services.find((s) => /fahr/i.test(s.name)) || { id: 0 };
  let dropped = false;
  const ok = await dialog({
    title: 'Angekommen', button: 'Eintragen',
    body: html`<p class="pk-form__wide">${now.number} ${now.customer || now.title}, ${hours(minutes)} unterwegs</p>
      ${field('Fahrt eintragen als', select('service_id', [['0', 'Nichts eintragen'], ...services.map((s) => [s.id, s.name, s.unit === 'hour' ? 'nach Zeit' : 'pauschal'])], road.id), { wide: true, help: 'Eine Pauschale zählt einmal, bei einer Leistung nach Zeit gilt die Dauer.' })}
      <div class="pk-form__wide tk-when" data-hours>${field('Datum', input('day', c.isoDay(new Date(now.start * 1000)), { type: 'date', required: true }))}${field('Von', input('start', at(now.start), { type: 'time', required: true }))}${field('Bis', input('end', c.endOf(at(now.start), minutes), { type: 'time', required: true }))}</div>
      ${field('Notiz', input('note', meters ? `Anfahrt, ${kilometers(meters)}` : 'Anfahrt', { maxlength: 1000 }), { wide: true })}
      ${check('watch', 'Stoppuhr für die Arbeit starten', true)}
      <div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain" data-throw>${icon('trash')} Fahrt verwerfen</button></div>`,
    ready: (el) => {
      const form = el.querySelector('form'), show = () => { el.querySelector('[data-hours]').hidden = services.find((s) => String(s.id) === form.elements.service_id.value)?.unit !== 'hour'; };
      form.elements.service_id.addEventListener('change', show);
      show();
      el.querySelector('[data-throw]').addEventListener('click', async () => { try { await api('DELETE', '/trip'); dropped = true; el.close(); toast('Fahrt verworfen.'); } catch (error) { oops(error); } });
    },
    save: async (f) => { await api('POST', '/trip/arrive', { ...f, service_id: Number(f.service_id), pause: 0 }); toast(f.watch ? 'Eingetragen, die Stoppuhr läuft.' : 'Eingetragen.'); },
  });
  if (!ok && !dropped) return;
  document.dispatchEvent(new Event('tk-watches'));
  if (ok) document.dispatchEvent(new CustomEvent('tk-go', { detail: { path: `/tickets/${now.ticket_id}`, replace: location.pathname === `/tickets/${now.ticket_id}` } })); else document.dispatchEvent(new Event('tk-reload'));
}
let driven = 0; // of the way that is on the page
document.addEventListener('click', (e) => { if (e.target.closest('[data-arrived]')) { const w = document.getElementById('watches'); if (w) w.open = false; arrived(location.pathname === `/tickets/${trip?.ticket_id}` ? driven : 0).catch(oops); } });

/** The part of a ticket about the way; what needs the service comes later. */
export const roadPanel = (t, address, may) => html`<section class="pk-panel pk-stack" data-road><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Fahrweg</h2></div>
    <div data-way>${state.settings.map_on ? html`<p class="pk-muted"><span class="pk-spinner" aria-hidden="true"></span> Weg wird gesucht …</p>` : html`<p>${address}</p>`}</div>
    <div class="pk-actions"><a class="pk-btn pk-btn--plain pk-btn--small" href="${navigation(address)}" target="_blank" rel="noopener noreferrer">${icon('external')} Navigation</a>${!may ? '' : trip?.ticket_id === t.id ? html`<button type="button" class="pk-btn pk-btn--small" data-arrived>${icon('check')} Angekommen</button>` : trip ? '' : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-setoff>${icon('play')} Losfahren</button>`}</div></section>`;

export async function fillRoad(page, t, address) {
  const el = page.querySelector('[data-road]');
  if (!el) return;
  driven = 0;
  el.querySelector('[data-setoff]')?.addEventListener('click', async (e) => { e.currentTarget.disabled = true; try { await setOff(t.id); document.dispatchEvent(new Event('tk-reload')); } catch (error) { oops(error); document.dispatchEvent(new Event('tk-reload')); } });
  if (!state.settings.map_on) return;
  const box = el.querySelector('[data-way]');
  let w;
  try { w = await api('GET', `/tickets/${t.id}/route`); } catch (error) { box.innerHTML = html`<p>${address}</p><p class="pk-muted">${error.message}</p>`; return; }
  if (w.off || w.problem) { box.innerHTML = html`<p>${address}</p>${w.problem ? html`<p class="pk-muted">${w.problem}</p>` : ''}`; return; }
  driven = w.meters;
  const words = html`<p><b>${long(w.minutes)}, ${kilometers(w.meters)}</b> ab ${w.from}<br>${address}</p>${w.exact ? '' : html`<p class="pk-muted">Die genaue Adresse kennt der Kartendienst nicht, das Ziel ist ungefähr.</p>`}`;
  box.innerHTML = html`${words}<div class="tk-way"></div><button type="button" class="pk-link" data-large>Karte vergrößern</button>${thanks(w.kind)}`;
  const map = box.querySelector('.tk-way');
  const draw = () => { if (map.isConnected) drawMap(map, w.line, w.tiles); };
  // the page is put in place after this; then there is a width to draw for
  new ResizeObserver(draw).observe(map);
  const large = () => dialog({ title: `Weg zu ${t.customer}`, wide: true, body: html`<div class="pk-form__wide">${words}<div class="tk-way tk-way--large"></div>${thanks(w.kind)}</div>`, ready: (d) => drawMap(d.querySelector('.tk-way'), w.line, w.tiles) });
  box.querySelector('[data-large]').addEventListener('click', large);
  map.addEventListener('click', (e) => { if (!e.target.closest('a')) large(); });
}

/** Adds to visits when to set off. One after the other: each may be a question to the service. */
export async function fillDrives(page) {
  if (!state.settings.map_on) return;
  for (const el of page.querySelectorAll('[data-drive]')) {
    try {
      const w = await api('GET', `/appointments/${el.dataset.drive}/route`);
      if (w.off || w.problem || !w.minutes) continue;
      const [h, m] = el.dataset.start.split(':').map(Number), at = h * 60 + m - w.minutes;
      el.textContent = `${at >= 0 ? `Losfahren ${c.endOf('00:00', at)}, ` : ''}${long(w.minutes)} ab ${w.from}`;
      el.hidden = false;
    } catch { return; } // it is an extra
  }
}
