// Stopwatches: one per ticket, with pauses. The top bar shows them all.
import * as c from './core.js';
import { loadTrip, tripNow, tripLine } from './roads.js';
import { endWatch } from './tickets.js';
const { html, icon, api, field, input, dialog, toast, oops, hours } = c;

let list = [];
const now = () => Math.floor(Date.now() / 1000);
const seconds = (w) => w.spans.reduce((n, s) => n + Math.max(0, (s.end || now()) - s.start), 0);
const clock = (w) => { const m = Math.floor(seconds(w) / 60); return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`; };
/** The stopwatch of a service, or the one of the whole ticket (position 0). */
export const watchOf = (ticket, position = 0) => list.find((w) => w.ticket_id === ticket && w.position_id === position);
export const watchById = (id) => list.find((w) => w.id === id);
export const watchButtons = (w, position = 0) => w ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="${w.running ? 'pause' : 'start'}" data-id="${w.running ? w.id : position}">${icon(w.running ? 'pause' : 'play')} ${w.running ? 'Pause' : 'Weiter'} <span class="tk-num" data-clock="${w.id}">${clock(w)}</span></button><button type="button" class="pk-btn pk-btn--red pk-btn--small" data-act="stop" data-id="${w.id}">${icon('stop')} Beenden</button>`
  : position ? html`<button type="button" class="pk-link" data-act="start" data-id="${position}">${icon('play')} Stoppuhr</button>`
    : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-pk-tip="Die Leistung wählst du beim Beenden" data-act="start">${icon('play')} Stoppuhr</button>`;

export async function loadWatches() {
  const before = list.filter((w) => w.running).map((w) => w.id);
  [list] = await Promise.all([api('GET', '/watches'), loadTrip()]);
  const paused = list.filter((w) => !w.running && before.includes(w.id));
  if (paused.length && list.some((w) => w.running && !before.includes(w.id))) toast(`${paused.map((w) => w.service ? `„${w.service}“` : w.number).join(' und ')} pausiert.`); // because another one began
  draw(true);
  return list;
}
document.addEventListener('tk-watches', () => loadWatches().catch(oops));

/** One line for each ticket with a stopwatch: what runs comes first. */
const line = (w) => html`<li class="tk-watch ${w.running ? 'tk-watch--on' : ''}"><span class="tk-watch__time tk-num" data-clock="${w.id}">${clock(w)}</span><a href="/tickets/${w.ticket_id}"><b>${w.title}</b><small>${w.number}${w.service ? `, ${w.service}` : ''}, ${w.running ? 'läuft' : 'pausiert'}</small></a>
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
    } else await api('POST', w.running ? `/watches/${w.id}/pause` : `/tickets/${w.ticket_id}/watch`, { position_id: w.position_id });
    await loadWatches();
    if (b.dataset.watch) el.open = true; // a menu closes with a click, but there may be more to pause
    document.dispatchEvent(new Event('tk-reload'));
  } catch (error) { oops(error); }
});

const maxRuns = 50; // times the server takes at once
/** What was measured: a time of its own for each run, from the start to the pause. */
export function measured(w) {
  const runs = [];
  for (const s of w.spans) {
    const start = Math.floor(s.start / 60), end = Math.max(start, Math.round((s.end || now()) / 60)), last = runs.at(-1);
    if (last && start <= last.end) last.end = Math.max(last.end, end); // hardly a pause at all
    else runs.push({ start, end });
  }
  const real = runs.filter((r) => r.end > r.start), kept = real.length ? real : runs.slice(-1);
  while (kept.length > maxRuns) { // the shortest pauses go first
    let at = 1;
    for (let k = 2; k < kept.length; k++) if (kept[k].start - kept[k - 1].end < kept[at].start - kept[at - 1].end) at = k;
    kept[at - 1].end = kept[at].end;
    kept.splice(at, 1);
  }
  return kept.map((r) => {
    const from = new Date(r.start * 60000), start = from.toTimeString().slice(0, 5), minutes = Math.max(1, r.end - r.start);
    return { day: c.isoDay(from), start, end: c.endOf(start, minutes), minutes };
  });
}

/** Ends a stopwatch: save its times, or throw them away. Closing the dialog lets it go on as it was. */
export async function stopWatch(w, services, note, polish) {
  const rows = measured(w), many = rows.length > 1; // then each time has a comment of its own
  let drop = false;
  return dialog({
    title: 'Stoppuhr beenden', wide: true, button: 'Zeit speichern',
    body: html`${field('Leistung', (id) => html`<select class="pk-input" id="${id}" name="position_id" required>${services}</select>`, { required: true, wide: true })}
      ${many ? html`<p class="pk-form__wide">Du hast zwischendurch pausiert: <b>${rows.length} Arbeitszeiten</b>, zusammen ${hours(rows.reduce((n, r) => n + r.minutes, 0))}</p>` : ''}
      ${rows.map((r, i) => html`<div class="pk-form__wide ${many ? 'tk-row' : ''}" data-run><div class="tk-when">${field('Datum', input(`day:${i}`, r.day, { type: 'date', required: true }))}${field('Von', input(`start:${i}`, r.start, { type: 'time', required: true }))}${field('Bis', input(`end:${i}`, r.end, { type: 'time', required: true }))}</div>
        ${many ? html`<div class="tk-row__text">${field('Was wurde gemacht?', input(`note:${i}`, i ? '' : note, { maxlength: 5000 }))}<button type="button" class="pk-iconbtn pk-iconbtn--red" data-skip aria-label="Zeit ab ${r.start} nicht eintragen" data-pk-tip="Nicht eintragen">${icon('trash')}</button></div>` : ''}</div>`)}
      ${many ? '' : html`${field('Was wurde gemacht?', c.area('note', note, { rows: 3 }), { wide: true })}${polish.button()}`}
      <p class="pk-help pk-form__wide">Mit „Abbrechen“ bleibt die Stoppuhr, wie sie ist.</p>
      <div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain" data-throw>${icon('trash')} Verwerfen, nichts speichern</button></div>`,
    ready: (el) => {
      polish.ready(el.querySelector('form'), () => w.ticket_id);
      el.addEventListener('click', (e) => { // one of the runs was no work after all
        const b = e.target.closest('[data-skip]');
        if (!b) return;
        b.closest('[data-run]').remove();
        const left = [...el.querySelectorAll('[data-run]')];
        left.forEach((run, i) => run.querySelectorAll('[name]').forEach((x) => { x.name = `${x.name.split(':')[0]}:${i}`; }));
        if (left.length === 1) left[0].querySelector('[data-skip]').remove();
      });
      el.querySelector('[data-throw]').addEventListener('click', async () => {
        if (!await window.pk95ui.confirm({ title: 'Stoppuhr verwerfen?', text: 'Die gemessene Zeit wird nicht eingetragen.', button: 'Verwerfen' })) return;
        try { await api('DELETE', `/watches/${w.id}`); drop = true; el.close(); toast('Verworfen.'); } catch (error) { oops(error); }
      });
    },
    save: async (f) => {
      const id = Number(f.position_id.slice(1)), times = Object.keys(f).filter((k) => k.startsWith('day:')).map((k) => k.slice(4)).map((i) => ({ day: f[`day:${i}`], start: f[`start:${i}`], end: f[`end:${i}`], note: f[`note:${i}`] ?? f.note }));
      await api('POST', `/watches/${w.id}/save`, { ...(f.position_id[0] === 's' ? { service_id: id } : { position_id: id }), times });
      toast('Zeit gespeichert.');
    },
  }).then(async (saved) => { if (!saved && !drop) return false; await loadWatches(); return true; });
}
