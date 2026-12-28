// Contracts: maintenance that comes back by itself, and the hours that are part of a contract.
import * as c from './core.js';
import { go, reload } from './tickets.js';
const { html, icon, api, can, field, input, area, select, check, dialog, toast, oops, hours, day } = c;

const rhythms = [['week:1', 'Jede Woche'], ['week:2', 'Alle zwei Wochen'], ['week:4', 'Alle vier Wochen'], ['month:1', 'Jeden Monat'], ['month:2', 'Alle zwei Monate'], ['month:3', 'Jedes Quartal'], ['month:6', 'Jedes halbe Jahr'], ['month:12', 'Jedes Jahr']];
const rhythm = (p) => c.nameIn(rhythms, `${p.unit}:${p.step}`) || `Alle ${p.step} ${p.unit === 'week' ? 'Wochen' : 'Monate'}`;
export const periods = [['month', 'Je Monat'], ['quarter', 'Je Quartal'], ['year', 'Je Jahr']];

/** How much of the hours of a contract is used. */
export function quotaBar(q) {
  const share = q.used / q.minutes * 100, tone = share > 100 ? 'pk-bar--red' : share >= 80 ? 'pk-bar--yellow' : 'pk-bar--green';
  return html`<div class="pk-usage"><div class="pk-bar ${tone}"><span style="--pk-value: ${Math.min(100, share).toFixed(1)}%"></span></div><span>${Math.round(share)} %</span></div>`;
}
export const quotaLeft = (q) => q.used <= q.minutes ? `${hours(q.minutes - q.used)} frei` : `${hours(q.used - q.minutes)} darüber`;

async function editPlan(p) {
  const [customers, users, services] = await Promise.all([api('GET', '/customers'), api('GET', '/users'), api('GET', '/services')]);
  const v = p || { priority: 'normal', lead: 7, active: true, unit: 'month', step: 1 }, every = `${v.unit}:${v.step}`;
  return dialog({
    title: p ? p.title : 'Neuer Wartungsplan', wide: true, button: p ? 'Speichern' : 'Anlegen',
    body: html`${field('Titel der Tickets', input('title', v.title, { required: true, maxlength: 200, placeholder: 'Zum Beispiel: Serverwartung' }), { required: true, wide: true })}
      ${field('Kunde', select('customer_id', [['', 'Bitte wählen'], ...customers.filter((x) => !x.archived || x.id === v.customer_id).map((x) => [x.id, x.name, x.number])], v.customer_id, { required: true }), { required: true })}
      ${field('Zuständig', select('assignee_id', [['0', 'Niemand'], ...users.filter((u) => u.active || u.id === v.assignee_id).map((u) => [u.id, u.name])], v.assignee_id || 0))}
      ${field('Wie oft?', select('every', [...rhythms, ...(c.nameIn(rhythms, every) ? [] : [[every, rhythm(v)]])], every))}${field('Nächste Fälligkeit', input('next', v.next, { type: 'date', required: true }), { required: true })}
      ${field('Ticket anlegen (Tage vorher)', input('lead', v.lead, { type: 'number', min: 0, max: 60 }), { help: 'So bleibt Zeit, einen Termin zu vereinbaren.' })}${field('Priorität', select('priority', c.priorities, v.priority))}
      ${field('Leistung', select('service_id', [['0', 'Keine'], ...services.filter((s) => !s.archived || s.id === v.service_id).map((s) => [s.id, s.name, s.unit === 'hour' ? 'nach Zeit' : 'pauschal'])], v.service_id || 0), { wide: true, help: 'Steht dann schon im Ticket, ihr tragt nur noch die Zeit ein.' })}
      ${field('Beschreibung', area('description', v.description, { rows: 3 }), { wide: true })}
      ${field('Checkliste', area('checklist', v.checklist, { rows: 6, placeholder: 'Ein Punkt je Zeile:\nUpdates einspielen\nDatensicherung zurückspielen und prüfen\nFreien Speicherplatz prüfen' }), { wide: true, help: 'Jedes Ticket bekommt sie zum Abhaken.' })}
      ${check('active', 'Aktiv', v.active, 'Ohne Häkchen entstehen keine neuen Tickets.')}`,
    save: async (f) => {
      const [unit, step] = f.every.split(':');
      await api(p ? 'PUT' : 'POST', p ? `/plans/${p.id}` : '/plans', { ...f, unit, step: Number(step), lead: Number(f.lead || 0), customer_id: Number(f.customer_id), assignee_id: Number(f.assignee_id), service_id: Number(f.service_id) });
      toast(p ? 'Gespeichert.' : 'Wartungsplan angelegt.');
    },
  });
}

export async function contracts(page) {
  const [plans, quotas] = await Promise.all([api('GET', '/plans'), api('GET', '/quotas')]), plan = can('plan'), today = c.isoDay(new Date());
  const act = (name, id, label, symbol, red) => html`<button type="button" class="pk-iconbtn ${red ? 'pk-iconbtn--red' : ''}" data-act="${name}" data-id="${id}" aria-label="${label}" data-pk-tip="${label}">${icon(symbol)}</button>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Verträge</h1><p>Regelmäßige Wartung und Stundenkontingente</p></div><div class="pk-actions">${plan ? html`<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neuer Wartungsplan</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Wartungspläne</h2></div>${plans.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Wartung</th><th>Rhythmus</th><th>Nächste Fälligkeit</th><th>Zuständig</th><th>Letztes Ticket</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${plans.map((p) => html`<tr class="${p.active ? '' : 'pk-table__off'}"><td><b>${p.title}</b><small>${p.customer}</small></td><td data-label="Rhythmus"><span>${rhythm(p)}<small>${p.checklist ? `${p.checklist.split('\n').length} Punkte` : ''}</small></span></td>
        <td data-label="Fällig"><span>${p.active ? html`${day(p.next)}<small>${p.lead && p.next > today ? `Ticket ${p.lead} Tage vorher` : ''}</small>` : html`<span class="pk-badge">Angehalten</span>`}</span></td><td data-label="Zuständig">${p.assignee || html`<span class="pk-muted">Niemand</span>`}</td>
        <td data-label="Letztes">${p.last_id ? html`<span><a class="pk-link" href="/tickets/${p.last_id}">T-${p.last_id + 1000}</a><small>${c.nameIn(c.statuses, p.last_status)}</small></span>` : html`<span class="pk-muted">–</span>`}</td>
        <td class="pk-table__act">${plan ? html`${act('run', p.id, 'Nächstes Ticket jetzt anlegen', 'play')}${act('edit', p.id, `${p.title} bearbeiten`, 'pencil')}${act('delete', p.id, `${p.title} löschen`, 'trash', true)}` : ''}</td></tr>`)}</tbody></table></div>` : c.empty('sync', 'Noch keine Wartungspläne', 'Zum Beispiel die monatliche Serverwartung. Das Ticket mit Checkliste entsteht dann von selbst.')}</section>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Stundenkontingente</h2></div>${quotas.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Kunde</th><th>Zeitraum</th><th>Verbraucht</th><th class="pk-table__num">Gearbeitet</th><th class="pk-table__num">Vereinbart</th></tr></thead><tbody>
      ${quotas.map((q) => html`<tr><td><b>${q.customer}</b></td><td data-label="Zeitraum">${day(q.from)} bis ${day(q.to)}</td><td data-label="Verbraucht">${quotaBar(q)}</td><td data-label="Gearbeitet" class="pk-table__num">${hours(q.used)}<small>${quotaLeft(q)}</small></td><td data-label="Vereinbart" class="pk-table__num">${hours(q.minutes)}</td></tr>`)}</tbody></table></div>` : c.empty('clock', 'Noch keine Kontingente', 'Unter Kunden trägst du ein, wie viele Stunden im Vertrag enthalten sind.')}</section>
    ${quotas.length ? html`<p class="pk-help">Gezählt wird die eingetragene Zeit ohne Aufrunden, die berechnet werden soll. Was übrig bleibt, geht nicht in den nächsten Zeitraum über.</p>` : ''}`;
  const find = (id) => plans.find((p) => String(p.id) === id);
  const actions = {
    edit: (id) => editPlan(find(id)),
    run: async (id) => {
      const p = find(id);
      if (!await window.pk95ui.confirm({ title: 'Ticket jetzt anlegen?', text: `„${p.title}“ für ${p.customer}, fällig am ${day(p.next)}. Der Plan geht danach beim nächsten Termin weiter.`, button: 'Anlegen', tone: 'blue' })) return;
      const r = await api('POST', `/plans/${id}/run`);
      toast('Ticket angelegt.');
      go(`/tickets/${r.id}`);
    },
    delete: async (id) => { if (await window.pk95ui.confirm({ title: 'Wartungsplan löschen?', text: 'Schon angelegte Tickets bleiben.', button: 'Löschen' })) { await api('DELETE', `/plans/${id}`); toast('Gelöscht.'); return true; } },
  };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (b) try { if (await actions[b.dataset.act](b.dataset.id)) reload(); } catch (error) { oops(error); }
  });
}
