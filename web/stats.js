// Statistics: what happened in a period, by customer, person and month.
import * as c from './core.js';
import { go } from './tickets.js';
const { html, icon, api, hours, day } = c;

function range(name) {
  const now = new Date(), y = now.getFullYear(), m = now.getMonth(), q = Math.floor(m / 3) * 3;
  return { month: [new Date(y, m, 1), new Date(y, m + 1, 0)], last: [new Date(y, m - 1, 1), new Date(y, m, 0)], quarter: [new Date(y, q, 1), new Date(y, q + 3, 0)], year: [new Date(y, 0, 1), new Date(y, 11, 31)] }[name].map(c.isoDay);
}
const presets = [['month', 'Monat'], ['last', 'Letzter Monat'], ['quarter', 'Quartal'], ['year', 'Jahr']];
const monthName = (v) => new Date(v + '-15T12:00').toLocaleDateString('de-DE', { month: 'long', year: 'numeric' });

export async function stats(page, { query }) {
  const [from, to] = range('month'), f = { from: query.get('from') || from, to: query.get('to') || to };
  const d = await api('GET', '/stats?' + new URLSearchParams(f));
  const stat = (symbol, value, label, small) => html`<div class="pk-stat">${icon(symbol)}<b>${value}</b><span>${label}<small>${small}</small></span></div>`;
  const table = (title, first, rows, name) => html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">${title}</h2></div>${rows.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>${first}</th><th class="pk-table__num">Neu</th><th class="pk-table__num">Erledigt</th><th class="pk-table__num">Gearbeitet</th><th class="pk-table__num">Davon berechenbar</th></tr></thead><tbody>
    ${rows.map((r) => html`<tr><td>${name(r)}</td><td data-label="Neu" class="pk-table__num">${r.new || '–'}</td><td data-label="Erledigt" class="pk-table__num">${r.done || '–'}</td><td data-label="Gearbeitet" class="pk-table__num">${r.worked ? hours(r.worked) : '–'}</td><td data-label="Berechenbar" class="pk-table__num">${r.charged ? hours(r.charged) : '–'}</td></tr>`)}</tbody></table></div>` : c.empty('clock', 'Nichts in diesem Zeitraum', 'Wähle einen anderen.')}</section>`;
  const total = d.responses.reduce((n, r) => ({ kept: n.kept + r.kept, missed: n.missed + r.missed }), { kept: 0, missed: 0 }), share = (r) => r.kept + r.missed ? `${Math.round(r.kept / (r.kept + r.missed) * 100)} %` : '–';
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Auswertung</h1><p>${day(f.from)} bis ${day(f.to)}</p></div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Zeitraum">${presets.map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${range(v).join() === [f.from, f.to].join()}">${l}</button>`)}</div>
      <form class="pk-filters"><div style="width: 150px"><input class="pk-input" type="date" name="from" value="${f.from}" aria-label="Von"></div><div style="width: 150px"><input class="pk-input" type="date" name="to" value="${f.to}" aria-label="Bis"></div></form></div></section>
    <div class="pk-stats"><section><h2>Alles zusammen</h2><div>${stat('mail', d.new, 'Neu', 'Tickets')}${stat('check', d.done, 'Erledigt', 'Tickets')}${stat('clock', hours(d.worked).replace(' Std.', ''), 'Stunden', 'gearbeitet')}${d.responses.length ? stat('signal', share(total), 'Rechtzeitig', 'reagiert') : ''}</div></section></div>
    ${d.responses.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Reaktionszeiten</h2></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Priorität</th><th class="pk-table__num">Tickets</th><th class="pk-table__num">Rechtzeitig</th><th class="pk-table__num">Zu spät</th><th class="pk-table__num">Noch offen</th><th class="pk-table__num">Im Schnitt nach</th></tr></thead><tbody>
      ${d.responses.map((r) => html`<tr><td><b>${c.nameIn(c.priorities, r.priority)}</b></td><td data-label="Tickets" class="pk-table__num">${r.total}</td><td data-label="Rechtzeitig" class="pk-table__num">${r.kept}<small>${share(r)}</small></td><td data-label="Zu spät" class="pk-table__num">${r.missed ? html`<span class="pk-badge pk-badge--red">${r.missed}</span>` : '0'}</td><td data-label="Noch offen" class="pk-table__num">${r.waiting}</td><td data-label="Im Schnitt" class="pk-table__num">${r.kept + r.missed ? hours(r.average) : '–'}</td></tr>`)}</tbody></table></div>
      <div class="pk-panel__foot"><span>Im Schnitt: gezählt sind nur die Geschäftszeiten.</span></div></section>` : ''}
    ${table('Nach Kunde', 'Kunde', d.customers, (r) => r.id ? html`<a class="pk-link" href="/tickets?state=all&amp;customer=${r.id}">${r.name}</a>` : html`<span class="pk-muted">Ohne Kunde</span>`)}
    ${table('Nach Person', 'Person', d.users, (r) => html`<b>${r.name}</b>`)}
    ${d.months.length > 1 ? table('Nach Monat', 'Monat', d.months, (r) => html`<b>${monthName(r.name)}</b>`) : ''}
    <p class="pk-help">Tickets zählen beim Zuständigen, Zeiten bei dem, der gearbeitet hat. Ob eine Zeit wirklich berechnet wird, entscheidet die Abrechnung.</p>`;
  const show = (a, b) => go('/stats?' + new URLSearchParams({ from: a, to: b }), true), form = page.querySelector('form');
  form.addEventListener('submit', (e) => e.preventDefault());
  form.addEventListener('change', () => { if (form.elements.from.value && form.elements.to.value) show(form.elements.from.value, form.elements.to.value); });
  page.querySelector('.pk-segments').addEventListener('click', (e) => { if (e.target.value) show(...range(e.target.value)); });
}
