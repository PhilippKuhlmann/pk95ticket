// The week as it was recorded: what stands on tickets, and the working hours nobody knows anything about.
import * as c from './core.js';
import { go, reload, recordTime } from './tickets.js';
import { planWork } from './dispatch.js';
const { html, icon, api, state, can, field, input, check, dialog, toast, oops, hours, day } = c;

const clock = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
const typed = (m) => m >= 1440 ? '00:00' : clock(m);
const weekdays = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'];
/** The two sides of the calendar. */
export const sides = (now) => html`<div class="pk-segments" role="group" aria-label="Ansicht">${[['', 'Geplant'], ['/times', 'Erfasst']].map(([path, label]) => html`<button type="button" data-side="/calendar${path}" aria-pressed="${path === now}">${label}</button>`)}</div>`;
export const onSides = (page) => page.addEventListener('click', (e) => { const b = e.target.closest('[data-side]'); if (b && b.getAttribute('aria-pressed') !== 'true') go(b.dataset.side); });

/** When somebody works, for every day of the week. */
export async function editHours(user) {
  const [now, business] = await Promise.all([api('GET', `/users/${user.id}/hours`), can('admin') ? api('GET', '/settings').then((d) => d.settings.hours) : null]);
  const row = (v, i) => html`<div class="tk-shift"><b>${weekdays[i]}</b>${[['from', 'von'], ['to', 'bis'], ['break_from', 'Pause von'], ['break_to', 'Pause bis']].map(([k, label]) => html`<label><span>${label}</span><input class="pk-input" type="time" name="${k}:${i}" value="${v[k]}" aria-label="${weekdays[i]} ${label}"></label>`)}</div>`;
  return dialog({
    title: `Arbeitszeiten von ${user.name}`, wide: true,
    body: html`<div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-copy>${icon('copy')} Montag auf Dienstag bis Freitag übertragen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-usual>8 bis 17 Uhr, Pause 12 bis 13 Uhr</button></div>
      <div class="pk-form__wide pk-stack">${now.map(row)}</div><p class="pk-help pk-form__wide">Leer heißt frei. Feiertage und Abwesenheiten zählen von selbst nicht mit. Freie Zeiten beim Einplanen richten sich auch danach.</p>`,
    ready: (el) => {
      const form = el.querySelector('form'), put = (i, v) => { for (const k of ['from', 'to', 'break_from', 'break_to']) { const x = form.elements[`${k}:${i}`]; x.value = v[k]; x.dispatchEvent(new Event('change', { bubbles: true })); } };
      const monday = () => Object.fromEntries(['from', 'to', 'break_from', 'break_to'].map((k) => [k, form.elements[`${k}:0`].value]));
      el.querySelector('[data-copy]').addEventListener('click', () => { for (let i = 1; i < 5; i++) put(i, monday()); });
      el.querySelector('[data-usual]').addEventListener('click', () => { for (let i = 0; i < 5; i++) put(i, { from: business?.[i].from || '08:00', to: business?.[i].to || '17:00', break_from: '12:00', break_to: '13:00' }); });
      if (business?.[0].from) el.querySelector('[data-usual]').textContent = 'Wie die Geschäftszeiten, Pause 12 bis 13 Uhr';
    },
    save: async (f) => { await api('PUT', `/users/${user.id}/hours`, now.map((_, i) => Object.fromEntries(['from', 'to', 'break_from', 'break_to'].map((k) => [k, f[`${k}:${i}`]])))); toast('Gespeichert.'); },
  });
}

/** Explains time without a ticket. b: a gap to fill, or an entry to change. */
async function otherTime(date, b) {
  const known = b?.kind === 'other';
  let drop = false;
  return dialog({
    title: known ? 'Zeit ohne Ticket' : 'Ohne Ticket festhalten', button: 'Speichern',
    body: html`<div class="pk-actions pk-form__wide">${['Büro', 'Besprechung', 'Weiterbildung', 'Längere Pause'].map((x) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-what="${x}">${x}</button>`)}</div>
      ${field('Was war es?', input('note', b?.note, { required: true, maxlength: 300 }), { required: true, wide: true })}
      <div class="pk-form__wide tk-when">${field('Datum', input('day', date, { type: 'date', required: true }))}${field('Von', input('start', b ? typed(b.from) : '', { type: 'time', required: true }))}${field('Bis', input('end', b ? typed(b.to) : '', { type: 'time', required: true }))}</div>
      ${check('work', 'Zählt als Arbeitszeit', known ? b.work : true, 'Wird nie berechnet und steht in keinem Bericht.')}${known ? html`<div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="drop">${icon('trash')} Löschen</button></div>` : ''}`,
    ready: (el) => {
      const form = el.querySelector('form');
      form.addEventListener('submit', (e) => { drop = e.submitter?.value === 'drop'; }, true);
      el.addEventListener('click', (e) => { const x = e.target.closest('[data-what]')?.dataset.what; if (!x) return; form.elements.note.value = x; form.elements.work.checked = x !== 'Längere Pause'; form.elements.note.dispatchEvent(new Event('input', { bubbles: true })); });
    },
    save: async (f) => { if (drop) await api('DELETE', `/other-times/${b.id}`); else await api(known ? 'PUT' : 'POST', known ? `/other-times/${b.id}` : '/other-times', f); toast(drop ? 'Gelöscht.' : 'Gespeichert.'); },
  });
}

/** Records what is missing: on the ticket that was planned there, or on one to choose. */
async function fill(date, b) {
  const preset = { day: date, start: clock(b.from), end: typed(b.to) };
  return recordTime(b.ticket_id ? { ticket: await api('GET', `/tickets/${b.ticket_id}`), preset } : { preset });
}

const scale = 1.1; // pixels a minute
/** Puts what overlaps side by side. */
function lanes(blocks) {
  const ends = [];
  for (const b of blocks) { let i = ends.findIndex((end) => end <= b.from); if (i < 0) i = ends.length; ends[i] = Math.max(b.to, b.from + 14 / scale); b.lane = i; }
  return Math.max(1, ends.length);
}

export async function recorded(page, { query }) {
  const first = query.get('week') ? new Date(query.get('week') + 'T12:00') : new Date();
  first.setDate(first.getDate() - (first.getDay() + 6) % 7);
  const shift = (n) => { const d = new Date(first); d.setDate(d.getDate() + n); return c.isoDay(d); }, today = c.isoDay(new Date());
  const users = await api('GET', '/users'), who = Number(query.get('user')) || state.user.id, mine = who === state.user.id, person = users.find((u) => u.id === who) || state.user;
  const { days, set } = await api('GET', '/workdays?' + new URLSearchParams({ from: shift(0), to: shift(6), user: who }));
  const link = (week, u = who) => '/calendar/times?' + new URLSearchParams({ ...(week ? { week } : {}), ...(u !== state.user.id ? { user: u } : {}) });
  const shown = days.filter((d, i) => i < 5 || d.blocks.length || d.target), all = shown.flatMap((d) => d.blocks);
  const from = Math.floor(Math.min(480, ...all.map((b) => b.from), ...shown.filter((d) => d.shift.from).map((d) => Number(d.shift.from.slice(0, 2)) * 60)) / 60) * 60, to = Math.ceil(Math.max(1020, ...all.map((b) => b.to)) / 60) * 60;
  const sum = (k) => days.reduce((n, d) => n + d[k], 0), gaps = sum('gap');
  const at = (b) => `--tk-top: ${((b.from - from) * scale).toFixed(1)}px; --tk-height: ${Math.max(14, (b.to - b.from) * scale - 2).toFixed(1)}px`;
  const block = (d, b, i, n) => {
    const time = `${clock(b.from)}–${clock(b.to)}`, id = `${d.day}:${i}`;
    if (b.kind === 'break') return html`<div class="tk-block tk-block--break" style="${at(b)}"><b class="tk-num">${time}</b> Pause</div>`;
    if (b.kind === 'gap') return mine && can('work', 'plan', 'judge') ? html`<div class="tk-block tk-block--gap" style="${at(b)}"><button type="button" data-fill="${id}" aria-label="Lücke ${time} füllen"><b class="tk-num">${time}</b> ${hours(b.minutes)} fehlen${b.ticket_id ? html`<small>Eingeplant war ${b.title}</small>` : ''}</button><button type="button" class="pk-link" data-other="${id}" aria-label="${time} ohne Ticket festhalten">Kein Ticket</button></div>`
      : html`<div class="tk-block tk-block--gap" style="${at(b)}"><b class="tk-num">${time}</b> ${hours(b.minutes)} fehlen</div>`;
    const place = `${at(b)}; --tk-lane: ${b.lane}; --tk-lanes: ${n}`;
    return html`<a class="tk-block" href="/tickets/${b.ticket_id}" style="${place}" title="${time} ${b.title}"><b class="tk-num">${time}</b> ${b.customer || b.title}<small>${b.customer ? b.title : ''}${b.note ? ` · ${b.note}` : ''}</small></a>`;
  };
  const other = (d, b, i, n) => { const inside = html`<b class="tk-num">${clock(b.from)}–${clock(b.to)}</b> ${b.note}`, style = `${at(b)}; --tk-lane: ${b.lane}; --tk-lanes: ${n}`; return mine ? html`<button type="button" class="tk-block tk-block--other" data-change="${d.day}:${i}" style="${style}">${inside}</button>` : html`<div class="tk-block tk-block--other" style="${style}">${inside}</div>`; };
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Einsatzplan</h1><p>${day(shift(0))} bis ${day(shift(6))}${mine ? '' : ` · ${person.name}`}</p></div><div class="pk-actions">
      <a class="pk-btn pk-btn--plain" href="${link(shift(-7))}" aria-label="Woche davor">${icon('back')}</a><a class="pk-btn pk-btn--plain" href="${link('')}">Diese Woche</a><a class="pk-btn pk-btn--plain" href="${link(shift(7))}" aria-label="Woche danach">${icon('arrow-right')}</a>
      ${can('plan') ? html`<button type="button" class="pk-btn pk-btn--plain" data-hours>${icon('clock')} Arbeitszeiten</button>` : ''}${mine ? html`<button type="button" class="pk-btn pk-btn--plain" data-without>Zeit ohne Ticket</button>${can('work', 'plan', 'judge') ? html`<button type="button" class="pk-btn" data-add>${icon('plus')} Zeit eintragen</button>` : ''}` : ''}</div></div>
    ${set ? gaps ? html`<div class="pk-note pk-note--yellow"><div><b>${hours(gaps)} fehlen in dieser Woche</b>${mine ? 'Klick auf eine gelbe Lücke und trag die Zeit ein, auf ein vorhandenes oder ein neues Ticket. War es keine Arbeit an einem Ticket, wähle „Kein Ticket“.' : 'So viel Arbeitszeit ist noch nicht erklärt.'}</div></div>` : ''
      : html`<div class="pk-note"><div><b>Noch keine Arbeitszeiten eingetragen</b>${can('plan') ? `Trag ein, wann ${mine ? 'du arbeitest' : `${person.name} arbeitet`}. Dann zeigt der Kalender die Lücken.` : 'Die Disposition trägt sie ein. Dann zeigt der Kalender dir die Lücken.'}</div>${can('plan') ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-hours>Eintragen</button>` : ''}</div>`}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head">${sides('/times')}${can('judge') ? html`<form class="pk-filters"><select class="pk-input" name="user" aria-label="Wer">${c.options(users.filter((u) => u.active || u.id === who).map((u) => [u.id, u.name]), who)}</select></form>` : ''}<span class="pk-muted tk-weeksum">${hours(sum('worked'))}${set ? ` von ${hours(sum('target'))}` : ''}</span></div>
      <div class="tk-hoursweek" style="--tk-days: ${shown.length}; --tk-full: ${((to - from) * scale).toFixed(0)}px"><div class="tk-axis" aria-hidden="true">${[...Array((to - from) / 60 + 1)].map((_, i) => html`<span style="top: ${(i * 60 * scale).toFixed(0)}px">${clock(from + i * 60)}</span>`)}</div>
        ${shown.map((d) => { const placed = d.blocks.filter((b) => b.kind === 'time' || b.kind === 'other'), n = lanes(placed); return html`<section class="${d.day === today ? 'tk-today' : ''}"><h3>${c.weekday(d.day)}<small>${day(d.day).slice(0, 6)}</small></h3><p class="tk-daysum">${d.off ? d.off : d.target ? `${hours(d.worked)} von ${hours(d.target)}` : d.worked ? hours(d.worked) : set ? 'Frei' : ''}</p>
          <div class="tk-blocks" data-date="${d.day}">${d.blocks.map((b, i) => b.kind === 'other' ? other(d, b, i, n) : block(d, b, i, n))}</div></section>`; })}</div></section>`;
  onSides(page);
  page.querySelector('form')?.addEventListener('change', (e) => go(link(query.get('week') || '', Number(e.target.value)), true));
  const found = (key) => { const [date, i] = [key.slice(0, 10), Number(key.slice(11))]; return [date, days.find((d) => d.day === date).blocks[i]]; };
  page.addEventListener('click', async (e) => {
    const empty = e.target.matches('.tk-blocks') && mine && can('work', 'plan', 'judge') && matchMedia('(min-width: 701px)').matches && e.target;
    const b = empty || e.target.closest('[data-fill], [data-other], [data-change], [data-hours], [data-without], [data-add]');
    if (!b) return;
    // an empty place in a day: from the quarter of an hour that was clicked, up to what comes next
    const free = () => {
      const d = days.find((x) => x.day === empty.dataset.date), start = Math.floor((from + (e.clientY - empty.getBoundingClientRect().top) / scale) / 15) * 15;
      return { day: d.day, start: clock(start), end: typed(Math.min(start + 60, ...d.blocks.map((x) => x.from).filter((x) => x > start))) };
    };
    try {
      const done = empty ? empty.dataset.date > today ? await planWork({ date: empty.dataset.date }) : await recordTime({ preset: free() }) : 'add' in b.dataset ? await recordTime({}) : 'hours' in b.dataset ? await editHours(person) : 'without' in b.dataset ? await otherTime(today) : b.dataset.fill ? await fill(...found(b.dataset.fill)) : await otherTime(...found(b.dataset.other || b.dataset.change));
      if (done) reload();
    } catch (error) { oops(error); }
  });
}
