// Charging: deciding about done tickets, joining them and handing them over.
import * as c from './core.js';
import { go, reload } from './tickets.js';
const { html, icon, api, can, field, select, area, dialog, toast, oops, hours, amount, day, when } = c;

const quantity = (l) => l.kind === 'hour' ? hours(l.billed) : `${amount(l.quantity)} ${l.kind === 'flat' ? '×' : l.unit}`;
const lines = (list) => html`<table class="tk-sum"><tbody>${list.map((l) => html`<tr><td>${l.name}${l.kind === 'hour' ? html`<small>${hours(l.worked)} gearbeitet${l.interval > 1 ? `, im ${l.interval}-Minuten-Takt` : ''}</small>` : ''}${l.work ? html`<small>${l.work}</small>` : ''}</td><td>${quantity(l)}</td></tr>`)}</tbody></table>`;

/** The decision about one ticket: everything in it, with a tick for what is charged. */
async function judge(id) {
  const t = await api('GET', `/tickets/${id}`);
  const box = (kind, x, on, body) => html`<label class="pk-check tk-pick"><input type="checkbox" data-kind="${kind}" value="${x}"${on ? html` checked` : ''}><span>${body}</span></label>`;
  let charge = '';
  return dialog({
    title: `${t.number} ${t.title}`, wide: true, button: 'Abrechenbar',
    body: html`<div class="pk-form__wide"><p class="pk-muted">${t.customer || 'Ohne Kunde'} · erledigt ${when(t.done)} · <a class="pk-link" href="/tickets/${t.id}" target="_blank" rel="noopener">Ticket öffnen</a>${t.reports.length ? html` · <a class="pk-link" href="/reports/${t.reports[0].id}" target="_blank" rel="noopener">Unterschriebener Bericht</a>` : ''}</p>${t.description ? html`<p class="tk-text tk-short">${t.description}</p>` : ''}</div>
      <fieldset class="pk-group pk-form__wide"><legend>Was wird berechnet?</legend>
        ${t.positions.map((p) => html`${box('positions', p.id, p.billable, html`<b>${p.name}</b>${p.unit === 'flat' ? ` ${amount(p.quantity)} ×` : ''}${p.note ? html`<small>${p.note}</small>` : ''}`)}${p.times.map((x) => html`<div class="tk-pick--sub">${box('times', x.id, x.billable, html`${day(x.day)} ${x.start}–${c.until(x)}, <b>${hours(x.minutes)}</b><small>${x.user}${x.note ? `: ${x.note}` : ''}</small>`)}</div>`)}`)}
        ${t.materials.map((m) => box('materials', m.id, m.billable, html`${m.name}, ${amount(m.quantity)} ${m.unit}${m.note ? html`<small>${m.note}</small>` : ''}`))}
        ${t.positions.length || t.materials.length ? '' : html`<p class="pk-muted">Keine Zeiten und kein Material erfasst.</p>`}</fieldset>
      ${field('Bemerkung', area('note', t.charge_note, { rows: 2, placeholder: 'Pflicht, wenn das Ticket nicht abrechenbar ist oder zurückgeht' }), { wide: true })}
      <div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="no">Nicht abrechenbar</button><button type="submit" class="pk-btn pk-btn--plain" value="back">Zurück an den Techniker</button></div>`,
    ready: (el) => el.querySelector('form').addEventListener('submit', (e) => { charge = e.submitter?.value || 'yes'; }, true),
    save: async (f, el) => {
      const off = (kind) => [...el.querySelectorAll(`[data-kind=${kind}]`)].filter((x) => !x.checked).map((x) => Number(x.value));
      await api('POST', `/tickets/${id}/charge`, { charge, note: f.note, off_times: off('times'), off_positions: off('positions'), off_materials: off('materials') });
      toast({ yes: 'Abrechenbar.', no: 'Nicht abrechenbar.', back: 'Zurück an den Techniker.' }[charge]);
    },
  });
}

/** Joins tickets; shows what comes of it before anything happens. */
async function handOver(ids) {
  let list = await api('POST', '/handovers/preview', { ids, mode: 'ticket' });
  const show = () => html`${list.map((h) => html`<section class="tk-joined"><b>${h.customer}</b><small>${h.tickets.map((t) => t.number).join(', ')}</small>${lines(h.lines)}<p class="tk-num"><b>${hours(h.billed)}</b> berechnet, ${hours(h.worked)} gearbeitet</p></section>`)}`;
  return dialog({
    title: ids.length === 1 ? 'Ein Ticket übergeben' : `${ids.length} Tickets zusammenfassen und übergeben`, wide: true, button: 'Übergeben',
    body: html`${ids.length > 1 ? field('Zeiten', select('mode', [['ticket', 'Gerundete Zeiten der Tickets zusammenzählen'], ['total', 'Erst alles zusammenzählen, dann einmal aufrunden']], 'ticket'), { wide: true, help: 'Gleiche Leistungen und gleiches Material werden ein Posten je Kunde.' }) : ''}
      <div class="pk-form__wide pk-stack" data-preview>${show()}</div><p class="pk-help pk-form__wide">Danach lassen sich die Tickets nicht mehr ändern. ${list.length > 1 ? `Es entstehen ${list.length} Übergaben, eine je Kunde.` : ''}</p>`,
    ready: (el) => el.querySelector('[name=mode]')?.addEventListener('change', async (e) => {
      try { list = await api('POST', '/handovers/preview', { ids, mode: e.target.value }); el.querySelector('[data-preview]').innerHTML = show(); } catch (error) { oops(error); }
    }),
    save: async (f) => { const made = await api('POST', '/handovers', { ids, mode: f.mode || 'ticket' }); toast(made.length === 1 ? `${made[0].number} übergeben.` : `${made.length} Übergaben angelegt.`); },
  });
}

const views = [['judge', 'Prüfen'], ['ready', 'Bereit'], ['done', 'Übergeben'], ['free', 'Nicht abrechenbar']];

export async function billing(page, { query }) {
  const view = views.some(([v]) => v === query.get('state')) ? query.get('state') : can('judge') ? 'judge' : 'ready', customer = query.get('customer') || '';
  const [list, customers] = await Promise.all([api('GET', view === 'done' ? `/handovers?customer=${customer}` : `/billing?state=${view}&customer=${customer}`), api('GET', '/customers')]);
  const text = { judge: 'Erledigte Tickets: Was wird berechnet?', ready: 'Freigegeben, bereit für das Abrechnungssystem', done: 'Was schon ans Abrechnungssystem ging', free: 'Erledigt, wird aber niemandem berechnet' }[view];
  const show = (s, cu) => go('/billing?' + new URLSearchParams({ state: s, ...(cu ? { customer: cu } : {}) }), true);
  const missing = html`<span class="pk-badge pk-badge--yellow">Ohne Kunde</span>`;
  const row = (t) => html`<tr>${view === 'ready' ? html`<td>${t.customer_id ? html`<label class="pk-check"><input type="checkbox" data-pick="${t.id}"><span class="pk-sr">${t.number} auswählen</span></label>` : ''}</td>` : ''}<td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number}${t.charge_note ? ` · ${t.charge_note}` : ''}</small></td>${view === 'ready' ? '' : html`<td data-label="Kunde">${t.customer || missing}</td>`}<td data-label="Erledigt">${when(t.done).split(',')[0]}</td><td data-label="Bericht">${t.signed ? html`<span class="pk-badge pk-badge--green">Unterschrieben</span>` : html`<span class="pk-muted">–</span>`}</td>
    <td data-label="Gearbeitet" class="pk-table__num">${hours(t.bill.worked)}</td><td data-label="Berechnet" class="pk-table__num">${view === 'free' ? '–' : hours(t.bill.billed)}</td><td class="pk-table__act">${can('judge') ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="judge" data-id="${t.id}">${view === 'judge' ? 'Prüfen' : 'Ändern'}</button>` : ''}</td></tr>`;
  const table = (l, group) => html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr>${view === 'ready' ? html`<th><label class="pk-check"><input type="checkbox" data-all="${group}"><span class="pk-sr">Alle auswählen</span></label></th>` : ''}<th>Ticket</th>${view === 'ready' ? '' : html`<th>Kunde</th>`}<th>Erledigt</th><th>Bericht</th><th class="pk-table__num">Gearbeitet</th><th class="pk-table__num">Berechnet</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>${l.map(row)}</tbody></table></div>`;
  const groups = [...new Set(list.map((t) => t.customer_id))].map((id) => list.filter((t) => t.customer_id === id));
  const nothing = { judge: ['check', 'Nichts zu prüfen', 'Sobald ein Ticket erledigt ist, steht es hier.'], ready: ['upload', 'Nichts bereit', 'Hier stehen Tickets, die als abrechenbar freigegeben sind.'], done: ['archive', 'Noch nichts übergeben', 'Übergaben stehen hier, mit ihrer CSV-Datei.'], free: ['info', 'Keine Tickets', 'Tickets, die ihr nicht berechnet, stehen hier.'] }[view];
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Abrechnung</h1><p>${text}</p></div><div class="pk-actions">${view === 'ready' && can('handover') && list.length ? html`<button type="button" class="pk-btn" data-act="handover" disabled>${icon('upload')} Zusammenfassen und übergeben</button>` : ''}</div></div>
    <div class="tk-bar"><div class="pk-segments" role="group" aria-label="Stand">${views.map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${v === view}">${l}</button>`)}</div><form class="pk-filters"><select class="pk-input" name="customer" aria-label="Kunde">${c.options([['', 'Alle Kunden'], ...customers.map((x) => [x.id, x.name])], customer)}</select></form></div>
    ${!list.length ? html`<section class="pk-panel pk-panel--flush">${c.empty(...nothing)}</section>`
    : view === 'ready' ? groups.map((l) => html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">${l[0].customer || missing}</h2><span class="pk-muted">${hours(l.reduce((n, t) => n + t.bill.billed, 0))}</span></div>${table(l, l[0].customer_id)}</section>`)
    : view === 'done' ? html`<section class="pk-panel pk-panel--flush"><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Übergabe</th><th>Kunde</th><th>Tickets</th><th class="pk-table__num">Berechnet</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>${list.map((h) => html`<tr class="${h.undone ? 'pk-table__off' : ''}"><td><button type="button" class="pk-link" data-act="lines" data-id="${h.id}">${h.number}</button><small>${when(h.created)}${h.author ? `, ${h.author}` : ''}</small></td><td data-label="Kunde">${h.customer || '–'}</td><td data-label="Tickets"><span>${h.tickets.map((t, i) => html`${i ? ', ' : ''}<a class="pk-link" href="/tickets/${t.id}">${t.number}</a>`)}</span></td><td data-label="Berechnet" class="pk-table__num">${hours(h.billed)}</td>
      <td class="pk-table__act">${h.undone ? html`<span class="pk-badge">Zurückgenommen</span>` : html`<a class="pk-btn pk-btn--plain pk-btn--small" href="/api/handovers/${h.id}/csv" download>${icon('download')} CSV</a>${can('handover') ? html`<button type="button" class="pk-iconbtn pk-iconbtn--red" data-act="back" data-id="${h.id}" aria-label="${h.number} zurücknehmen" data-pk-tip="Zurücknehmen">${icon('refresh')}</button>` : ''}`}</td></tr>`)}</tbody></table></div></section>`
    : html`<section class="pk-panel pk-panel--flush">${table(list)}</section>`}`;
  const picked = () => [...page.querySelectorAll('[data-pick]:checked')].map((x) => Number(x.dataset.pick));
  page.addEventListener('change', (e) => {
    if (e.target.name === 'customer') { show(view, e.target.value); return; }
    if ('all' in e.target.dataset) e.target.closest('table').querySelectorAll('[data-pick]').forEach((x) => { x.checked = e.target.checked; });
    const b = page.querySelector('[data-act=handover]');
    if (b) b.disabled = !picked().length;
  });
  page.querySelector('.pk-segments').addEventListener('click', (e) => { if (e.target.matches('button')) show(e.target.value, customer); });
  const actions = {
    judge: (id) => judge(id), handover: () => handOver(picked()),
    lines: async (id) => { const h = list.find((x) => String(x.id) === id); await dialog({ title: `${h.number}, ${h.customer}`, wide: true, body: html`<div class="pk-form__wide">${lines(h.lines)}</div>` }); },
    back: async (id) => { const h = list.find((x) => String(x.id) === id); if (await window.pk95ui.confirm({ title: `${h.number} zurücknehmen?`, text: 'Die Tickets lassen sich dann wieder ändern und neu übergeben. Im Abrechnungssystem musst du die Übergabe selbst entfernen.', button: 'Zurücknehmen' })) { await api('DELETE', `/handovers/${id}`); toast('Zurückgenommen.'); return true; } },
  };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b || b.disabled) return;
    try { if (await actions[b.dataset.act](b.dataset.id)) reload(); } catch (error) { oops(error); }
  });
}
