// The page of a customer: everything one needs with them on the phone.
import * as c from './core.js';
import { reload, editTicket, take, startOn, ticketBadges } from './tickets.js';
import { editCustomer, portalAccess } from './pages.js';
import { quotaBar, quotaLeft } from './contracts.js';
import { dateBadge } from './tickets.js';
import { projectBar } from './projects.js';
import { personList, editPerson } from './persons.js';
const { html, icon, api, state, can, hours, day, when, oops } = c;

const late = (t) => t.due && t.due < c.isoDay(new Date());

/** What can be done with an open ticket from a list: take it, or go on with it with a stopwatch. */
export const ticketActions = (t) => !can('work', 'plan') ? '' : html`<span class="pk-actions tk-do">${t.assignee_id === state.user.id ? html`<span class="pk-badge pk-badge--blue">Deins</span>` : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-take="${t.id}">Übernehmen</button>`}
  <button type="button" class="pk-iconbtn" data-start="${t.id}" aria-label="${t.number} mit Stoppuhr weitermachen" data-pk-tip="Mit Stoppuhr weitermachen">${icon('play')}</button></span>`;
/** Makes these buttons work inside el; list are the tickets behind them. */
export function onTicketActions(el, list) {
  el.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-take], [data-start]');
    if (!b) return;
    const t = list.find((x) => String(x.id) === (b.dataset.take || b.dataset.start));
    b.disabled = true;
    try { if (b.dataset.take) { if (await take(t)) reload(); } else await startOn(t); } catch (error) { oops(error); } finally { b.disabled = false; }
  });
}

export async function customer(page, { params, title }) {
  const d = await api('GET', `/customers/${params[0]}/overview`), x = d.customer, address = [x.street, `${x.zip} ${x.city}`.trim()].filter(Boolean).join(', ');
  title(x.name);
  const running = await api('GET', `/projects?customer=${x.id}`);
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/customers">${icon('back')} Kunden</a><h1>${x.name} ${x.archived ? html`<span class="pk-badge">Archiviert</span>` : ''}</h1><p>${[x.number, d.open.length === 1 ? 'ein offenes Ticket' : `${d.open.length} offene Tickets`].filter(Boolean).join(' · ')}</p></div>
      <div class="pk-actions">${can('work', 'plan') && !x.archived ? html`<button type="button" class="pk-btn" data-new>${icon('plus')} Neues Ticket</button>` : ''}${can('plan', 'judge', 'handover') ? html`<a class="pk-btn pk-btn--plain" href="/customers/${x.id}/month">${icon('list')} Monatsbericht</a>` : ''}${can('catalog') ? html`<button type="button" class="pk-btn pk-btn--plain" data-edit>${icon('pencil')} Bearbeiten</button><button type="button" class="pk-btn pk-btn--plain" data-portal>${icon('key')} Portal</button>` : ''}</div></div>
    <div class="tk-ticket"><div class="pk-stack">
      <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Offen</h2></div>${d.open.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Ticket</th><th>Status</th><th>Zuständig</th><th>Fällig</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
        ${d.open.map((t) => html`<tr><td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number} · ${when(t.created)}</small></td><td data-label="Status"><span class="pk-actions">${c.statusBadge(t)}${ticketBadges(t)}</span></td><td data-label="Zuständig">${t.assignee || html`<span class="pk-muted">Niemand</span>`}</td>
          <td data-label="Fällig">${t.due ? html`<span class="${late(t) ? 'pk-badge pk-badge--red' : ''}">${day(t.due)}</span>` : html`<span class="pk-muted">–</span>`}</td><td>${ticketActions(t)}</td></tr>`)}</tbody></table></div>` : c.empty('check', 'Nichts offen', 'Bei diesem Kunden ist alles erledigt.')}</section>
      ${d.done.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Zuletzt erledigt</h2><a class="pk-link" href="/tickets?state=all&amp;customer=${x.id}">Alle Tickets</a></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Ticket</th><th>Erledigt</th><th>Zuständig</th></tr></thead><tbody>
        ${d.done.map((t) => html`<tr><td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number}</small></td><td data-label="Erledigt">${when(t.done).split(',')[0]}</td><td data-label="Zuständig">${t.assignee || html`<span class="pk-muted">Niemand</span>`}</td></tr>`)}</tbody></table></div></section>` : ''}
    </div><div class="pk-stack">
      <section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Ansprechpartner</h2>${can('work', 'plan', 'catalog') && !x.archived ? html`<button type="button" class="pk-link" data-person="new">Hinzufügen</button>` : ''}</div>${d.persons.length ? personList(d.persons) : html`<p class="pk-muted">Noch niemand eingetragen.</p>`}
        ${address || x.note ? html`<dl class="pk-kv">${address ? html`<div><dt>Adresse</dt><dd>${address}</dd></div>` : ''}${x.note ? html`<div><dt>Notiz</dt><dd class="tk-text">${x.note}</dd></div>` : ''}</dl>` : ''}</section>
      ${d.appointments.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Nächste Termine</h2></div>${d.appointments.map((a) => html`<div><b>${c.weekday(a.day)}, ${day(a.day)}</b> ${dateBadge(a)}<br><small>${a.start} bis ${c.endOf(a.start, a.minutes)} Uhr, ${a.user}</small><br><a class="pk-link" href="/tickets/${a.ticket_id}">${a.title}</a></div>`)}</section>` : ''}
      ${running.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Projekte</h2></div>${running.map((p) => html`<div><a class="pk-link" href="/projects/${p.id}">${p.title}</a>${projectBar(p)}</div>`)}</section>` : ''}
      ${d.quota ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Kontingent</h2></div>${quotaBar(d.quota)}<p class="pk-help">${hours(d.quota.used)} von ${hours(d.quota.minutes)} bis ${day(d.quota.to)}, ${quotaLeft(d.quota)}</p></section>` : ''}
      ${d.plans.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Wartung</h2></div>${d.plans.map((p) => html`<div>${p.title}<br><small>nächste Fälligkeit ${day(p.next)}</small></div>`)}</section>` : ''}
    </div></div>`;
  onTicketActions(page, d.open);
  page.querySelector('[data-new]')?.addEventListener('click', () => editTicket(null, { customer_id: x.id, contact: x.contact, phone: x.phone, email: x.email }).catch(oops));
  page.querySelector('[data-edit]')?.addEventListener('click', () => editCustomer(x).then((ok) => ok && reload()).catch(oops));
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-person], [data-person-drop]');
    if (!b) return;
    const drop = b.dataset.personDrop, p = d.persons.find((one) => !one.source && String(one.id) === (drop || b.dataset.person));
    try {
      if (drop) {
        if (!await window.pk95ui.confirm({ title: `${p.name} entfernen?`, text: 'In vorhandenen Tickets bleiben Name und Nummer stehen.', button: 'Entfernen' })) return;
        await api('DELETE', `/persons/${p.id}`);
      } else if (!await (b.dataset.person === 'main' ? editCustomer(x) : editPerson(x.id, p))) return;
      reload();
    } catch (error) { oops(error); }
  });
  page.querySelector('[data-portal]')?.addEventListener('click', () => portalAccess(x).catch(oops));
}
