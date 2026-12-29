// Stopwatches: one per ticket, with pauses. The top bar shows them all.
import * as c from './core.js';
import { loadTrip, tripNow, tripLine } from './roads.js';
import { endWatch } from './tickets.js';
const { html, icon, api, field, input, dialog, toast, oops, hours } = c;

let list = [];
const now = () => Math.floor(Date.now() / 1000);
const seconds = (w) => w.spans.reduce((n, s) => n + Math.max(0, (s.end || now()) - s.start), 0);
const clock = (w) => { const m = Math.floor(seconds(w) / 60); return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`; };
export const watchOf = (ticket) => list.find((w) => w.ticket_id === ticket);
export const watchButtons = (w) => w ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="${w.running ? 'pause' : 'start'}">${icon(w.running ? 'pause' : 'play')} ${w.running ? 'Pause' : 'Weiter'} <span class="tk-num" data-clock="${w.id}">${clock(w)}</span></button><button type="button" class="pk-btn pk-btn--red pk-btn--small" data-act="stop">${icon('stop')} Beenden</button>`
  : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="start">${icon('play')} Stoppuhr</button>`;

export async function loadWatches() {
  const before = list.filter((w) => w.running).map((w) => w.id);
  [list] = await Promise.all([api('GET', '/watches'), loadTrip()]);
  const paused = list.filter((w) => !w.running && before.includes(w.id));
  if (paused.length && list.some((w) => w.running && !before.includes(w.id))) toast(`${paused.map((w) => w.number).join(' und ')} pausiert.`); // because another one began
  draw(true);
  return list;
}
document.addEventListener('tk-watches', () => loadWatches().catch(oops));

/** One line for each ticket with a stopwatch: what runs comes first. */
const line = (w) => html`<li class="tk-watch ${w.running ? 'tk-watch--on' : ''}"><span class="tk-watch__time tk-num" data-clock="${w.id}">${clock(w)}</span><a href="/tickets/${w.ticket_id}"><b>${w.title}</b><small>${w.number}, ${w.running ? 'läuft' : 'pausiert'}</small></a>
  <button type="button" class="pk-iconbtn tk-watch__do" data-watch="${w.id}" aria-label="${w.number} ${w.running ? 'pausieren' : 'fortsetzen'}" data-pk-tip="${w.running ? 'Pause' : 'Weiter'}">${icon(w.running ? 'pause' : 'play')}</button><button type="button" class="pk-iconbtn tk-watch__do tk-watch__stop" data-watch-stop="${w.id}" aria-label="${w.number} beenden" data-pk-tip="Beenden">${icon('stop')}</button></li>`;
function draw(changed) {
  const el = document.getElementById('watches');
  document.querySelectorAll('[data-clock]').forEach((x) => { const w = list.find((one) => String(one.id) === x.dataset.clock); if (w) x.textContent = clock(w); });
  if (!el) return;
  const trip = tripNow();
  el.hidden = !list.length && !trip;
  const on = list.filter((w) => w.running), first = on[0] || list[0];
  el.querySelector('summary').innerHTML = first ? html`${icon(on.length ? 'clock' : 'pause')} <span class="tk-num">${clock(first)}</span>${list.length > 1 ? html`<span class="pk-count">${list.length}</span>` : ''}` : trip ? html`${icon('play')} <span class="pk-only-large">Unterwegs</span>` : '';
  if (!el.open || changed === true) el.querySelector('.pk-menu__box').innerHTML = html`${trip ? html`<p>Unterwegs</p><ul class="tk-watches">${tripLine()}</ul>` : ''}${list.length ? html`<p>${list.length === 1 ? 'Deine Stoppuhr' : `Deine ${list.length} Stoppuhren`}</p><ul class="tk-watches">${[...on, ...list.filter((w) => !w.running)].map(line)}</ul>` : ''}`;
}
setInterval(draw, 5000);
document.addEventListener('click', async (e) => {
  const b = e.target.closest('[data-watch], [data-watch-stop]');
  if (!b) return;
  const w = list.find((x) => String(x.id) === (b.dataset.watch || b.dataset.watchStop)), el = document.getElementById('watches');
  try {
    if (b.dataset.watchStop) {
      el.open = false;
      if (!await endWatch(w)) return;
    } else await api('POST', w.running ? `/watches/${w.id}/pause` : `/tickets/${w.ticket_id}/watch`, {});
    await loadWatches();
    if (b.dataset.watch) el.open = true; // a menu closes with a click, but there may be more to pause
    document.dispatchEvent(new Event('tk-reload'));
  } catch (error) { oops(error); }
});

/** What was measured, one time per day: from the first start to the last end, the gaps as a pause. */
function measured(w) {
  const at = (s) => new Date(s * 1000), days = new Map();
  for (const s of w.spans) { const d = c.isoDay(at(s.start)); days.set(d, [...(days.get(d) || []), { start: s.start, end: s.end || now() }]); }
  return [...days].map(([day, spans]) => {
    const start = spans[0].start, worked = Math.max(1, Math.round(spans.reduce((n, s) => n + s.end - s.start, 0) / 60));
    const whole = Math.max(worked, Math.floor(spans.at(-1).end / 60) - Math.floor(start / 60));
    const from = at(start).toTimeString().slice(0, 5);
    return { day, start: from, end: c.endOf(from, whole), pause: whole - worked };
  });
}

/** Ends a stopwatch: save its times, or throw them away. Closing the dialog lets it go on as it was. */
export async function stopWatch(w, services, note, polish) {
  const rows = measured(w);
  let drop = false;
  return dialog({
    title: 'Stoppuhr beenden', wide: true, button: 'Zeit speichern',
    body: html`${field('Leistung', (id) => html`<select class="pk-input" id="${id}" name="position_id" required>${services}</select>`, { required: true, wide: true })}
      ${rows.map((r, i) => html`<div class="pk-form__wide tk-row"><div class="tk-when tk-when--4">${field('Datum', input(`day:${i}`, r.day, { type: 'date', required: true }))}${field('Von', input(`start:${i}`, r.start, { type: 'time', required: true }))}${field('Bis', input(`end:${i}`, r.end, { type: 'time', required: true }))}${field('Pause (Min.)', input(`pause:${i}`, r.pause, { type: 'number', min: 0, max: 1440 }))}</div></div>`)}
      ${field('Was wurde gemacht?', c.area('note', note, { rows: 3 }), { wide: true })}${polish.button()}
      <p class="pk-help pk-form__wide">Gemessen: ${hours(Math.max(1, Math.round(seconds(w) / 60)))} Mit „Abbrechen“ bleibt die Stoppuhr, wie sie ist.</p>
      <div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain" data-throw>${icon('trash')} Verwerfen, nichts speichern</button></div>`,
    ready: (el) => {
      polish.ready(el.querySelector('form'), () => w.ticket_id);
      el.querySelector('[data-throw]').addEventListener('click', async () => {
        if (!await window.pk95ui.confirm({ title: 'Stoppuhr verwerfen?', text: 'Die gemessene Zeit wird nicht eingetragen.', button: 'Verwerfen' })) return;
        try { await api('DELETE', `/watches/${w.id}`); drop = true; el.close(); toast('Verworfen.'); } catch (error) { oops(error); }
      });
    },
    save: async (f) => {
      const id = Number(f.position_id.slice(1)), times = rows.map((_, i) => ({ day: f[`day:${i}`], start: f[`start:${i}`], end: f[`end:${i}`], pause: Number(f[`pause:${i}`] || 0), note: f.note }));
      await api('POST', `/watches/${w.id}/save`, { ...(f.position_id[0] === 's' ? { service_id: id } : { position_id: id }), times });
      toast('Zeit gespeichert.');
    },
  }).then(async (saved) => { if (!saved && !drop) return false; await loadWatches(); return true; });
}
