// "Mein Tag": what counts today for the one who is signed in.
import * as c from './core.js';
import { ticketTable, editTicket, recordTime, reload } from './tickets.js';
import { mentionList, seen } from './mentions.js';
import { openCall } from './call.js';
import { fillDrives } from './roads.js';
import { hintLine, recordHint } from './week.js';
const { html, icon, api, state, can, hours, day, toast, oops } = c;

/** A part with nothing in it takes one line. */
const none = (title, text) => html`<section class="pk-panel tk-closed"><h2 class="pk-panel__title">${title}</h2><span class="pk-muted">${text}</span></section>`;
const more = (title, list, text) => list.length ? html`<details class="pk-panel pk-panel--flush tk-fold"><summary class="pk-panel__head"><h2 class="pk-panel__title">${title} <span class="pk-count pk-count--plain">${list.length}</span></h2><span class="pk-muted">${text}</span>${icon('chevron-down')}</summary>${ticketTable(list, false)}</details>` : '';

export async function myDay(page) {
  const d = await api('GET', '/day'), today = c.isoDay(new Date()), works = can('work', 'plan');
  const guesses = d.missing.slice().reverse().flatMap((x) => x.hints.map((h) => [x.day, h])).slice(0, 3); // the calendar has them all
  const now = d.appointments.filter((a) => a.day === today), next = d.appointments.filter((a) => a.day > today);
  const date = (a) => html`<li><time>${a.day === today ? '' : html`${c.weekday(a.day).slice(0, 2)}, ${day(a.day).slice(0, 6)}<br>`}${a.start}–${c.endOf(a.start, a.minutes)}</time><div><a class="pk-link" href="/tickets/${a.ticket_id}">${a.customer || a.title}</a><small>${a.customer ? a.title : a.number}</small><small>${a.kind === 'work' ? 'Eingeplante Arbeitszeit' : a.address}${a.note ? ` · ${a.note}` : ''}</small>${a.kind === 'work' ? '' : html`<small data-drive="${a.id}" data-start="${a.start}" hidden></small>`}</div></li>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Mein Tag</h1><p>${c.weekday(today)}, ${day(today)} · heute ${hours(d.today)}, diese Woche ${hours(d.week)} erfasst</p></div>
      <div class="pk-actions">${works ? html`<button type="button" class="pk-btn pk-btn--plain" data-phone>${icon('phone')} Anruf annehmen</button><button type="button" class="pk-btn pk-btn--plain" data-time>${icon('clock')} Zeit eintragen</button><button type="button" class="pk-btn" data-new>${icon('plus')} Neues Ticket</button>` : ''}</div></div>
    <div class="tk-ticket"><div class="pk-stack">
      ${d.mentions.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Für dich</h2><button type="button" class="pk-link" data-read>Alle als gelesen</button></div>${mentionList(d.mentions)}</section>` : ''}
      ${d.first.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Zuerst dran</h2></div>${ticketTable(d.first, false)}</section>` : none('Zuerst dran', 'Nichts Dringendes oder Fälliges')}
      ${d.open.length || d.unassigned ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Außerdem offen</h2>${d.unassigned ? html`<a class="pk-link" href="/tickets?assignee=-1">${d.unassigned === 1 ? 'Ein Ticket' : `${d.unassigned} Tickets`} ohne Zuständigen</a>` : ''}</div>${d.open.length ? ticketTable(d.open, false) : ''}</section>` : none('Außerdem offen', 'Sonst nichts')}
      ${more('Wartet', d.waiting, 'auf Kunde oder Ware')}${more('Ruht', d.resting, 'noch nicht wieder dran')}
    </div><div class="pk-stack">
      ${now.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Termine heute</h2><a class="pk-link" href="/calendar?user=${state.user.id}">Einsatzplan</a></div><ul class="pk-list">${now.map(date)}</ul></section>` : none('Termine heute', 'Keine')}
      ${next.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Nächste Termine</h2><a class="pk-link" href="/calendar?user=${state.user.id}">Einsatzplan</a></div><ul class="pk-list">${next.slice(0, 3).map(date)}</ul></section>` : ''}
      ${d.missing.length && works ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Lücken in deiner Arbeitszeit</h2><a class="pk-link" href="/calendar">Kalender</a></div><ul class="tk-missing">${d.missing.slice().reverse().map((x) => html`<li><a class="pk-link" href="/calendar?week=${x.day}">${x.day === today ? 'Heute' : `${c.weekday(x.day)}, ${day(x.day).slice(0, 6)}`}</a><b class="tk-num">${hours(x.minutes)}</b></li>`)}</ul>${guesses.length ? html`<div><span class="pk-label">War es das?</span>${guesses.map(([date, h], i) => hintLine(h, html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-guess="${i}" aria-label="${h.title} am ${day(date)} eintragen">Eintragen</button>`, date))}</div>` : ''}</section>` : ''}
      ${d.gaps.length && works ? html`<section class="pk-panel pk-stack" data-gaps><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Fehlt hier eine Zeit? <span class="pk-count pk-count--yellow">${d.gaps.length}</span></h2></div>${d.gaps.slice(0, 8).map((g, i) => html`<div class="tk-other"><a class="pk-link" href="/tickets/${g.ticket_id}">${g.title}</a><small>${g.start ? `Termin am ${day(g.day).slice(0, 6)}, ${g.start} Uhr` : `Erledigt am ${day(g.day).slice(0, 6)}`}${g.customer ? ` · ${g.customer}` : ''}</small><span class="pk-actions tk-do"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-fill="${i}">Zeit eintragen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-none="${i}">Keine Zeit</button></span></div>`)}</section>` : ''}
      ${d.times.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Heute erfasst</h2><a class="pk-link" href="/times">Zeiten</a></div><ul class="pk-list">${d.times.slice().reverse().map((x) => html`<li><time>${x.start}–${c.until(x)}</time><div><a class="pk-link" href="/tickets/${x.ticket_id}">${x.ticket}</a><small>${hours(x.minutes)} · ${x.note || x.service}</small></div></li>`)}</ul></section>` : none('Heute erfasst', 'Noch keine Zeit')}
    </div></div>`;
  fillDrives(page);
  page.querySelectorAll('[data-guess]').forEach((b) => b.addEventListener('click', async () => { try { if (await recordHint(...guesses[Number(b.dataset.guess)])) reload(); } catch (error) { oops(error); } }));
  const on = (name, run) => page.querySelectorAll(`[data-${name}]`).forEach((b) => b.addEventListener('click', async () => { try { if (await run(d.gaps[Number(b.dataset[name])])) reload(); } catch (error) { oops(error); } }));
  on('phone', () => { openCall(); });
  on('new', () => { editTicket().catch(oops); });
  on('time', () => recordTime({}));
  on('read', async () => { await seen(0); return true; });
  on('fill', async (g) => recordTime({ ticket: await api('GET', `/tickets/${g.ticket_id}`), preset: { day: g.day, start: g.start, end: g.start ? c.endOf(g.start, g.minutes) : '' } }));
  on('none', async (g) => { await api('POST', '/day/no-time', { ticket: g.ticket_id, day: g.day }); toast('Gemerkt, hier fehlt nichts.'); return true; });
}
