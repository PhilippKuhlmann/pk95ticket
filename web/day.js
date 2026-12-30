// "Mein Tag": what counts today for the one who is signed in.
import * as c from './core.js';
import { ticketTable, ticketBadges, editTicket, recordTime, reload } from './tickets.js';
import { projectBar } from './projects.js';
import { arrange, place, numbers } from './tiles.js';
import { reading, sequence, settle } from './grid.js';
import { mentionList, seen } from './mentions.js';
import { openCall } from './call.js';
import { fillDrives } from './roads.js';
import { hintLine, recordHint } from './week.js';
const { html, icon, api, state, can, hours, day, toast, oops } = c;

/** A part with nothing in it takes one line. */
const none = (title, text) => html`<section class="pk-panel tk-closed"><h2 class="pk-panel__title">${title}</h2><span class="pk-muted">${text}</span></section>`;

/** Tickets in a narrow column: a table would not fit. */
const narrow = (list) => html`<ul class="pk-list tk-narrow">${list.map((t) => html`<li><div><a class="pk-link" href="/tickets/${t.id}">${t.title}</a><small>${[t.number, t.customer, t.due ? `fällig ${day(t.due).slice(0, 6)}` : ''].filter(Boolean).join(' · ')}</small><span class="pk-actions">${c.statusBadge(t)}${ticketBadges(t)}</span></div></li>`)}</ul>`;
const shown = 25; // tickets in a tile

export async function myDay(page) {
  const [d, views] = await Promise.all([api('GET', '/day'), api('GET', '/views')]), today = c.isoDay(new Date()), works = can('work', 'plan');
  const guesses = d.missing.slice().reverse().flatMap((x) => x.hints.map((h) => [x.day, h])).slice(0, 3); // the calendar has them all
  const now = d.appointments.filter((a) => a.day === today), next = d.appointments.filter((a) => a.day > today);
  const date = (a) => html`<li><time>${a.day === today ? '' : html`${c.weekday(a.day).slice(0, 2)}, ${day(a.day).slice(0, 6)}<br>`}${a.start}–${c.endOf(a.start, a.minutes)}</time><div><a class="pk-link" href="/tickets/${a.ticket_id}">${a.customer || a.title}</a><small>${a.customer ? a.title : a.number}</small><small>${a.kind === 'work' ? 'Eingeplante Arbeitszeit' : a.address}${a.note ? ` · ${a.note}` : ''}</small>${a.kind === 'work' ? '' : html`<small data-drive="${a.id}" data-start="${a.start}" hidden></small>`}</div></li>`;
  // a table where there is room for it, otherwise one below the other: the tile decides, also while it is pulled
  const list = (tickets) => html`<div class="tk-roomy">${ticketTable(tickets, false)}</div><div class="tk-slim">${narrow(tickets)}</div>`;
  const grid = !!d.layout?.tiles?.length;
  const panel = (title, body, link = '') => html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">${title}</h2>${link}</div>${body}</section>`;
  const fold = (title, tickets, text) => !tickets.length ? '' : grid ? panel(title, list(tickets), html`<span class="pk-muted">${text}</span>`) : html`<details class="pk-panel pk-panel--flush tk-fold"><summary class="pk-panel__head"><h2 class="pk-panel__title">${title} <span class="pk-count pk-count--plain">${tickets.length}</span></h2><span class="pk-muted">${text}</span>${icon('chevron-down')}</summary>${list(tickets)}</details>`;
  const plan = html`<a class="pk-link" href="/calendar?user=${state.user.id}">Einsatzplan</a>`;
  const of = async (title, query, empty) => { const found = await api('GET', '/tickets?' + query); return found.length ? panel(title, list(found.slice(0, shown)), html`<a class="pk-link" href="/tickets?${query}">${found.length > shown ? `Alle ${found.length}` : 'Liste'}</a>`) : none(title, empty); };

  // right: where a tile stands if nobody moved it; extra: only on the page if somebody wants it
  const tiles = {
    mentions: { title: 'Für dich', draw: () => d.mentions.length ? panel('Für dich', mentionList(d.mentions), html`<button type="button" class="pk-link" data-read>Alle als gelesen</button>`) : '' },
    first: { title: 'Zuerst dran', draw: () => d.first.length ? panel('Zuerst dran', list(d.first)) : none('Zuerst dran', 'Nichts Dringendes oder Fälliges') },
    open: { title: 'Außerdem offen', draw: () => d.open.length || d.unassigned ? panel('Außerdem offen', d.open.length ? list(d.open) : '', d.unassigned ? html`<a class="pk-link" href="/tickets?assignee=-1">${d.unassigned === 1 ? 'Ein Ticket' : `${d.unassigned} Tickets`} ohne Zuständigen</a>` : '') : none('Außerdem offen', 'Sonst nichts') },
    waiting: { title: 'Wartet', draw: () => fold('Wartet', d.waiting, 'auf Kunde oder Ware') },
    resting: { title: 'Ruht', draw: () => fold('Ruht', d.resting, 'noch nicht wieder dran') },
    today: { title: 'Termine heute', right: true, draw: () => now.length ? panel('Termine heute', html`<ul class="pk-list">${now.map(date)}</ul>`, plan) : none('Termine heute', 'Keine') },
    next: { title: 'Nächste Termine', right: true, draw: () => next.length ? panel('Nächste Termine', html`<ul class="pk-list">${next.slice(0, 3).map(date)}</ul>`, plan) : '' },
    ...(works ? {
      missing: { title: 'Lücken in deiner Arbeitszeit', right: true, draw: () => d.missing.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Lücken in deiner Arbeitszeit</h2><a class="pk-link" href="/calendar">Kalender</a></div><ul class="tk-missing">${d.missing.slice().reverse().map((x) => html`<li><a class="pk-link" href="/calendar?week=${x.day}">${x.day === today ? 'Heute' : `${c.weekday(x.day)}, ${day(x.day).slice(0, 6)}`}</a><b class="tk-num">${hours(x.minutes)}</b></li>`)}</ul>${guesses.length ? html`<div><span class="pk-label">War es das?</span>${guesses.map(([on, h], i) => hintLine(h, html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-guess="${i}" aria-label="${h.title} am ${day(on)} eintragen">Eintragen</button>`, on))}</div>` : ''}</section>` : '' },
      gaps: { title: 'Fehlt hier eine Zeit?', right: true, draw: () => d.gaps.length ? html`<section class="pk-panel pk-stack" data-gaps><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Fehlt hier eine Zeit? <span class="pk-count pk-count--yellow">${d.gaps.length}</span></h2></div>${d.gaps.slice(0, 8).map((g, i) => html`<div class="tk-other"><a class="pk-link" href="/tickets/${g.ticket_id}">${g.title}</a><small>${g.start ? `Termin am ${day(g.day).slice(0, 6)}, ${g.start} Uhr` : `Erledigt am ${day(g.day).slice(0, 6)}`}${g.customer ? ` · ${g.customer}` : ''}</small><span class="pk-actions tk-do"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-fill="${i}">Zeit eintragen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-none="${i}">Keine Zeit</button></span></div>`)}</section>` : '' },
    } : {}),
    recorded: { title: 'Heute erfasst', right: true, draw: () => d.times.length ? panel('Heute erfasst', html`<ul class="pk-list">${d.times.slice().reverse().map((x) => html`<li><time>${x.start}–${c.until(x)}</time><div><a class="pk-link" href="/tickets/${x.ticket_id}">${x.ticket}</a><small>${hours(x.minutes)} · ${x.note || x.service}</small></div></li>`)}</ul>`, html`<a class="pk-link" href="/times">Zeiten</a>`) : none('Heute erfasst', 'Noch keine Zeit') },
    // only for those who want them
    unassigned: { title: 'Ohne Zuständigen', extra: true, draw: () => of('Ohne Zuständigen', 'assignee=-1', 'Alles verteilt') },
    month: { title: 'Arbeitszeit im Monat', extra: true, size: [4, 4], draw: async () => {
      const month = today.slice(0, 7), m = (await api('GET', `/month-hours?month=${month}`)).find((x) => x.user_id === state.user.id);
      return html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Arbeitszeit im Monat</h2><a class="pk-link" href="/times/month?month=${month}">Alle Tage</a></div><dl class="pk-kv"><div><dt>Gearbeitet</dt><dd>${hours(m.worked)}</dd></div>${m.set ? html`<div><dt>Soll bis gestern</dt><dd>${hours(m.target)}</dd></div><div><dt>${m.balance < 0 ? 'Weniger' : 'Mehr'}</dt><dd><b>${hours(Math.abs(m.balance))}</b></dd></div>` : ''}</dl></section>`;
    } },
    projects: { title: 'Projekte', extra: true, size: [4, 5], draw: async () => { const all = await api('GET', '/projects'); return all.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Projekte</h2><a class="pk-link" href="/projects">Alle</a></div>${all.slice(0, 5).map((p) => html`<div><a class="pk-link" href="/projects/${p.id}">${p.title}</a>${projectBar(p)}</div>`)}</section>` : none('Projekte', 'Keine laufenden'); } },
    ...Object.fromEntries(views.map((v) => [`view:${v.id}`, { title: v.name, extra: true, draw: () => of(v.name, v.query, 'Kein Ticket') }])),
  };
  // the tiles somebody made: a number that leads to what it counts, or a list
  const number = (v, value, link, long) => html`<a class="pk-panel tk-number${v.tone ? ` tk-number--${v.tone}` : ''}${long ? ' tk-number--long' : ''}" href="${link}"><b>${value}</b><span>${v.title}</span></a>`;
  const time = (m) => hours(m).replace(' Std.', '');
  const sources = {
    today: () => [time(d.today), '/times'], week: () => [time(d.week), '/times'], missing: () => [time(d.missing.reduce((n, x) => n + x.minutes, 0)), '/calendar'], dates: () => [now.length, '/calendar'],
    balance: async () => { const m = (await api('GET', `/month-hours?month=${today.slice(0, 7)}`)).find((x) => x.user_id === state.user.id); return [`${m.balance > 0 ? '+' : m.balance < 0 ? '−' : ''}${time(Math.abs(m.balance))}`, '/times/month']; },
  };
  const define = (v) => ({
    title: v.title, extra: true, small: v.show === 'count',
    draw: async () => {
      if (v.show === 'list') return of(v.title, v.query, 'Kein Ticket');
      if (numbers[v.source]) { const [value, link] = await sources[v.source](); return number(v, value, link, v.source !== 'dates'); }
      return number(v, (await api('GET', '/tickets/count?' + v.query)).count, `/tickets${v.query ? '?' + v.query : ''}`);
    },
  });
  for (const v of d.layout?.own || []) tiles[v.key] = define(v);
  // one tile that fails does not take the others with it
  const draw = async (key) => { try { return await tiles[key].draw(); } catch (error) { return none(tiles[key].title, error instanceof c.Problem ? error.message : 'Lässt sich nicht laden'); } };
  const drawn = async (keys) => Promise.all(keys.map(async (k) => [k, await draw(k)]));
  let inner;
  if (grid) {
    const all = reading(settle(d.layout.tiles.filter((t) => tiles[t.key]))), parts = new Map(await drawn(all.map((t) => t.key))), order = sequence(all, d.layout.phone);
    inner = html`<div class="tk-grid">${all.map((t) => html`<div class="tk-tile${tiles[t.key].small ? ' tk-small' : ''}" data-tile="${t.key}" style="${place(t, order.indexOf(t.key))}">${String(parts.get(t.key)) ? parts.get(t.key) : none(tiles[t.key].title, 'Gerade nichts')}</div>`)}</div>`;
  } else { // as it is for everybody who has not arranged anything, or did so when there were only two columns
    const before = d.layout?.left || d.layout?.right, keys = (right) => before ? (d.layout[right ? 'right' : 'left'] || []).filter((k) => tiles[k]) : Object.entries(tiles).filter(([, t]) => !t.extra && !!t.right === right).map(([k]) => k);
    const column = async (right) => html`<div class="pk-stack" data-column>${(await drawn(keys(right))).map(([k, part]) => html`<div class="tk-tile" data-tile="${k}"${String(part) ? '' : html` hidden`}>${part}</div>`)}</div>`;
    inner = html`<div class="tk-day">${await Promise.all([column(false), column(true)])}</div>`;
  }
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Mein Tag</h1><p>${c.weekday(today)}, ${day(today)} · heute ${hours(d.today)}, diese Woche ${hours(d.week)} erfasst</p></div>
      <div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain" data-arrange>${icon('apps')} Anpassen</button>${works ? html`<button type="button" class="pk-btn pk-btn--plain" data-phone>${icon('phone')} Anruf annehmen</button><button type="button" class="pk-btn pk-btn--plain" data-time>${icon('clock')} Zeit eintragen</button><button type="button" class="pk-btn" data-new>${icon('plus')} Neues Ticket</button>` : ''}</div></div>
    <div class="tk-daybox">${inner}</div>`;
  page.querySelector('[data-arrange]').addEventListener('click', () => arrange(page, { layout: d.layout, tiles, draw, define }));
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
