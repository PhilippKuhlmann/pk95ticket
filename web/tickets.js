// Overview, list of tickets and the ticket itself with services, times and material.
import * as c from './core.js';
import { watchOf, watchById, watchButtons, loadWatches, stopWatch } from './watch.js';
import { editAppointment, appointmentText, planWork, mayPlan } from './dispatch.js';
import { roadPanel, fillRoad } from './roads.js';
import { projectPanel, chooseProject } from './projects.js';
import { quotaBar, quotaLeft } from './contracts.js';
import { solve, sumUp, entry, openChat, lastChat, sumUpChat, setSolved } from './helper.js';
import { withNames, offerNames, seen } from './mentions.js';
import { openCall } from './call.js';
import { personsOf, personIn, personMenu, editPerson, callLink } from './persons.js';
const { html, icon, api, state, isAdmin, can, field, input, area, select, check, dialog, toast, oops, hours, amount, day, when } = c;

export const go = (path, replace) => document.dispatchEvent(new CustomEvent('tk-go', { detail: { path, replace } }));
export const reload = () => document.dispatchEvent(new Event('tk-reload'));

const overdue = (t) => t.due && t.status !== 'done' && t.due < c.isoDay(new Date());
const dueText = (t) => t.due ? html`<span class="${overdue(t) ? 'pk-badge pk-badge--red' : ''}">${day(t.due)}</span>` : html`<span class="pk-muted">–</span>`;

/** Until when somebody has to react, as long as nobody did. */
export function respondBadge(t) {
  if (!t.respond_by || t.responded || t.status === 'done') return '';
  const left = t.respond_by - Date.now() / 1000;
  return html`<span class="pk-badge ${left < 0 ? 'pk-badge--red' : left < 3600 ? 'pk-badge--yellow' : ''}">${left < 0 ? 'Reaktion überfällig' : `Reagieren bis ${when(t.respond_by)}`}</span>`;
}

/** Resting until a day, or back from it today. */
const snoozeBadge = (t) => t.snooze === 'after' ? html`<span class="pk-badge">Noch nicht dran</span>` : t.snooze ? html`<span class="pk-badge">Ruht bis ${day(t.snooze).slice(0, 6)}</span>` : t.woken && t.status !== 'done' && c.isoDay(new Date(t.woken * 1000)) === c.isoDay(new Date()) ? html`<span class="pk-badge pk-badge--blue">Wieder dran</span>` : '';
const mailBadge = (t) => t.suggest_kind === 'remind' ? html`<span class="pk-badge pk-badge--blue">Erinnerung bereit</span>` : t.suggested ? html`<span class="pk-badge pk-badge--blue">Rückfrage bereit</span>` : '';
/** What a list says about a ticket beside its status. */
export const ticketBadges = (t) => html`${c.priorityBadge(t)}${respondBadge(t)}${snoozeBadge(t)}${t.accepted ? '' : html`<span class="pk-badge pk-badge--yellow">Ungeprüft</span>`}${mailBadge(t)}`;

export function ticketTable(list, columns = true, pick = false) {
  return html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr>${pick ? html`<th class="tk-pickcell"><label class="pk-check"><input type="checkbox" data-pick-all aria-label="Alle auswählen"><span></span></label></th>` : ''}<th>Ticket</th><th>Status</th>${columns ? html`<th>Kunde</th><th>Zuständig</th>` : ''}<th>Fällig</th><th class="pk-table__num">Zeit</th></tr></thead><tbody>
    ${list.map((t) => html`<tr>${pick ? html`<td class="tk-pickcell">${t.billed || t.merged_into ? '' : html`<label class="pk-check"><input type="checkbox" data-pick="${t.id}" aria-label="${t.number} auswählen"><span></span></label>`}</td>` : ''}<td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number}${columns ? '' : ` · ${t.customer || 'ohne Kunde'}`}${t.project ? ` · Projekt ${t.project}` : ''}</small></td>
      <td data-label="Status"><span class="pk-actions">${c.statusBadge(t)}${ticketBadges(t)}</span></td>
      ${columns ? html`<td data-label="Kunde">${t.customer || html`<span class="pk-badge pk-badge--yellow">Nicht zugeordnet</span>`}</td><td data-label="Zuständig">${t.assignee || html`<span class="pk-muted">Niemand</span>`}</td>` : ''}
      <td data-label="Fällig">${dueText(t)}</td><td data-label="Zeit" class="pk-table__num">${t.minutes ? hours(t.minutes) : '–'}</td></tr>`)}</tbody></table></div>`;
}

export async function overview(page) {
  const [d, steps] = await Promise.all([api('GET', '/overview'), isAdmin() ? api('GET', '/setup-steps') : []]), n = d.counts, todo = steps.filter((x) => !x.done && !x.skipped && !x.extra);
  const stat = (href, name, tone, value, label, small) => html`<a class="pk-stat ${tone && value ? 'pk-stat--' + tone : ''}" href="${href}">${icon(name)}<b>${value}</b><span>${label}<small>${small}</small></span></a>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Übersicht</h1><p>Heute ${hours(n.today)}, diese Woche ${hours(n.week)} erfasst</p></div>
    <div class="pk-actions">${can('work', 'plan') ? html`<button type="button" class="pk-btn pk-btn--plain" data-phone>${icon('phone')} Anruf annehmen</button><button type="button" class="pk-btn pk-btn--plain" data-time>${icon('clock')} Zeit eintragen</button><button type="button" class="pk-btn" data-new>${icon('plus')} Neues Ticket</button>` : ''}</div></div>
    ${d.mail_error && can('plan') ? html`<div class="pk-note pk-note--red" role="alert"><div><b>Das Postfach lässt sich nicht abrufen</b>${d.mail_error}</div><a class="pk-btn pk-btn--plain pk-btn--small" href="${isAdmin() ? '/settings/mailbox' : '/inbox'}">Ansehen</a></div>` : ''}
    ${d.microsoft_ends ? html`<div class="pk-note pk-note--yellow"><div><b>Der Schlüssel für Microsoft 365 läuft am ${c.day(d.microsoft_ends)} ab</b>Danach kommen über Microsoft keine E-Mails mehr herein oder hinaus. Richte ihn vorher noch einmal ein.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/settings/microsoft">Ansehen</a></div>` : ''}
    ${todo.length ? html`<div class="pk-note"><div><b>${todo.length === 1 ? 'Ein Schritt fehlt' : `${todo.length} Schritte fehlen`} noch zur fertigen Einrichtung</b>Als Nächstes: ${todo[0].title}.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/settings/setup">Ansehen</a></div>` : ''}
    ${n.mails_bad && can('plan') ? html`<div class="pk-note pk-note--yellow"><div><b>${n.mails_bad === 1 ? 'Eine E-Mail wartet' : `${n.mails_bad} E-Mails warten`} auf die KI</b>Klappt es weiter nicht, wird daraus ein Ticket ohne KI.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/inbox">Ansehen</a></div>` : ''}
    ${n.suggested ? html`<div class="pk-note"><div><b>${n.suggested === 1 ? 'Eine E-Mail an einen Kunden liegt' : `${n.suggested} E-Mails an Kunden liegen`} bereit</b>Die KI hat sie geschrieben, weil Angaben oder eine Antwort fehlen. Du musst sie nur noch abschicken.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/tickets?state=suggested">Ansehen</a></div>` : ''}
    <div class="pk-stats"><section><h2>Offene Tickets</h2><div>${stat('/tickets?state=new', 'mail', '', n.new, 'Neu', 'unbearbeitet')}${stat('/tickets', 'play', '', n.open, 'In Arbeit', 'begonnen')}
      ${stat('/tickets?state=waiting', 'clock', '', n.waiting, 'Wartet', 'auf Kunde oder Ware')}${n.asleep ? stat('/tickets?state=asleep', 'moon', '', n.asleep, 'Ruht', 'bis zur Wiedervorlage') : ''}${stat('/tickets?state=overdue', 'warn', 'red', n.overdue, 'Überfällig', 'Termin vorbei')}${state.settings.sla_on ? stat('/tickets?state=respond', 'signal', n.late ? 'red' : 'yellow', n.respond, 'Reaktion', n.late ? `${n.late} zu spät` : 'steht aus') : ''}</div></section>
      ${can('plan') ? html`<section><h2>Disposition</h2><div>${stat('/dispatch', 'mail', 'yellow', n.incoming, 'Eingang', 'zu prüfen')}${stat('/tickets?assignee=-1', 'user', 'yellow', n.unassigned, 'Verteilen', 'niemand zuständig')}</div></section>` : ''}
      ${can('judge', 'handover') ? html`<section><h2>Abrechnung</h2><div>${stat('/billing?state=judge', 'check', 'yellow', n.judge, 'Prüfen', 'erledigt')}${stat('/billing?state=ready', 'upload', 'green', n.ready, 'Bereit', 'zu übergeben')}</div></section>` : ''}</div>
    ${d.appointments.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Meine Termine</h2><a class="pk-link" href="/calendar?user=${state.user.id}">Einsatzplan</a></div><ul class="pk-list">${d.appointments.map((a) => html`<li><time>${c.weekday(a.day).slice(0, 2)}, ${day(a.day).slice(0, 6)}<br>${a.start}–${c.endOf(a.start, a.minutes)}</time><div><a class="pk-link" href="/tickets/${a.ticket_id}">${a.customer || a.title}</a><small>${a.customer ? a.title : a.number}</small><small>${a.kind === 'work' ? 'Eingeplante Arbeitszeit' : a.address}${a.note ? ` · ${a.note}` : ''}</small></div></li>`)}</ul></section>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Meine Tickets</h2><a class="pk-link" href="/tickets?assignee=${state.user.id}">Alle ${n.mine}</a></div>
      ${d.mine.length ? ticketTable(d.mine, false) : c.empty('check', 'Dir ist nichts zugewiesen', 'Neue Tickets stehen darunter.')}</section>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Noch ohne Zuständigen</h2><a class="pk-link" href="/tickets?assignee=-1">Alle ${n.unassigned}</a></div>
      ${d.unassigned.length ? ticketTable(d.unassigned, false) : c.empty('check', 'Alles verteilt', 'Jedes offene Ticket hat einen Zuständigen.')}</section>`;
  page.querySelector('[data-new]')?.addEventListener('click', () => editTicket().catch(oops));
  page.querySelector('[data-phone]')?.addEventListener('click', () => openCall().catch(oops));
  page.querySelector('[data-time]')?.addEventListener('click', () => recordTime({}).then((ok) => ok && reload()).catch(oops));
}

export const states = [['open', 'Offen'], ['incoming', 'Ungeprüft'], ['new', 'Neu'], ['working', 'In Arbeit'], ['waiting', 'Wartet'], ['asleep', 'Ruht'], ['overdue', 'Überfällig'], ['respond', 'Reaktion steht aus'], ['suggested', 'E-Mail bereit'], ['done', 'Erledigt'], ['billed', 'Übergeben'], ['all', 'Alle']];

export async function list(page, { query }) {
  const [customers, users] = await Promise.all([api('GET', '/customers'), api('GET', '/users')]);
  const f = { state: query.get('state') || 'open', q: query.get('q') || '', customer: query.get('customer') || '', assignee: query.get('assignee') || '', priority: query.get('priority') || '' };
  let views = await api('GET', '/views');
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Tickets</h1><p data-count></p></div><div class="pk-actions">${isAdmin() ? html`<a class="pk-btn pk-btn--plain" href="/trash">${icon('trash')} Papierkorb</a>` : ''}${can('work', 'plan') ? html`<button type="button" class="pk-btn" data-new>${icon('plus')} Neues Ticket</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><form class="pk-filters" role="search">
      <label class="pk-search">${icon('search')}<span class="pk-sr">Tickets suchen</span><input class="pk-input" name="q" type="search" placeholder="Nummer, Titel, Kunde" value="${f.q}"></label>
      <select class="pk-input" name="state" aria-label="Status">${c.options(states, f.state)}</select>
      <select class="pk-input" name="customer" aria-label="Kunde">${c.options([['', 'Alle Kunden'], ...customers.map((x) => [x.id, x.name, x.number])], f.customer)}</select>
      <select class="pk-input" name="assignee" aria-label="Zuständig">${c.options([['', 'Alle Zuständigen'], ['-1', 'Niemand'], ...users.map((u) => [u.id, u.name])], f.assignee)}</select>
      <select class="pk-input" name="priority" aria-label="Priorität">${c.options([['', 'Jede Priorität'], ...c.priorities], f.priority)}</select></form><div class="tk-views" data-views></div></div><div data-list></div></section><div data-bulk hidden class="tk-bulk"></div>`;
  const form = page.querySelector('form');
  let run = 0;
  const draw = async () => {
    const mine = ++run, params = new URLSearchParams(Object.entries(c.values(form)).filter(([k, v]) => v && !(k === 'state' && v === 'open')));
    const found = await api('GET', '/tickets?' + params);
    if (mine !== run) return;
    drawViews();
    if (page.isConnected) history.replaceState(null, '', '/tickets' + (String(params) ? '?' + params : ''));
    page.querySelector('[data-count]').textContent = found.length === 1 ? 'Ein Ticket' : `${found.length} Tickets`;
    page.querySelector('[data-list]').innerHTML = found.length ? ticketTable(found, true, can('work', 'plan')) : c.empty('search', 'Kein Ticket gefunden', 'Ändere die Suche oder lege ein neues Ticket an.');
    bar();
  };
  const bar = bulk(page, users, () => draw());
  // filters with a name: the own ones and those for everybody
  const plain = (q) => { const p = new URLSearchParams(q); p.sort(); return String(p); };
  const filter = () => plain(Object.entries(c.values(form)).filter(([k, v]) => v && !(k === 'state' && v === 'open')));
  const box = page.querySelector('[data-views]');
  const drawViews = () => {
    const now = filter(), active = views.find((v) => plain(v.query) === now), mine = active && (active.user_id === state.user.id || (active.shared && isAdmin()));
    box.innerHTML = html`${views.map((v) => html`<a class="pk-btn pk-btn--plain pk-btn--small" href="/tickets${v.query ? '?' + v.query : ''}"${v === active ? html` aria-current="true"` : ''}${v.shared ? html` title="Für alle"` : ''}>${v.name}</a>`)}
      ${mine ? html`<button type="button" class="pk-link" data-view="edit">${icon('pencil')} Ansicht ändern</button>` : !active && now ? html`<button type="button" class="pk-link" data-view="save">${icon('plus')} Als Ansicht speichern</button>` : ''}`;
    box.hidden = !box.children.length;
  };
  const editView = async (v) => {
    let drop = false;
    return dialog({
      title: v ? 'Ansicht ändern' : 'Als Ansicht speichern',
      body: html`${field('Name', input('name', v?.name || '', { required: true, maxlength: 60, placeholder: 'Zum Beispiel: Dringend ohne Techniker' }), { required: true, wide: true })}${can('plan') ? check('shared', 'Für alle Kollegen', v?.shared, 'Sonst siehst nur du sie.') : ''}${v ? html`<div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="drop" formnovalidate>${icon('trash')} Ansicht löschen</button></div>` : ''}`,
      ready: (el) => { el.querySelector('[name=name]').focus(); el.querySelector('form').addEventListener('submit', (e) => { drop = e.submitter?.value === 'drop'; }, true); },
      save: async (x) => { if (drop) await api('DELETE', `/views/${v.id}`); else await api(v ? 'PUT' : 'POST', v ? `/views/${v.id}` : '/views', { name: x.name, shared: x.shared ?? !!v?.shared, query: filter() }); toast(drop ? 'Ansicht gelöscht. Die Tickets bleiben.' : 'Ansicht gespeichert.'); },
    });
  };
  box.addEventListener('click', async (e) => {
    const what = e.target.closest('[data-view]')?.dataset.view;
    if (!what) return;
    try { if (await editView(what === 'edit' ? views.find((v) => plain(v.query) === filter()) : null)) { views = await api('GET', '/views'); drawViews(); } } catch (error) { oops(error); }
  });
  form.addEventListener('submit', (e) => e.preventDefault());
  form.addEventListener('input', c.later(() => draw().catch(oops)));
  form.addEventListener('change', () => draw().catch(oops));
  page.querySelector('[data-new]')?.addEventListener('click', () => editTicket().catch(oops));
  await draw();
}

/** Makes a ticket one's own; asks first if it is a colleague's. */
export async function take(t) {
  if (t.assignee_id && t.assignee_id !== state.user.id && !await window.pk95ui.confirm({ title: `${t.number} übernehmen?`, text: `Das Ticket gehört ${t.assignee}. Danach bist du zuständig, im Verlauf steht der Wechsel. Sag am besten kurz Bescheid.`, button: 'Übernehmen', tone: 'blue' })) return false;
  const r = await api('POST', '/tickets/bulk', { ids: [t.id], assignee: state.user.id });
  if (r.refused.length) throw new c.Problem(r.refused[0]);
  toast(`${t.number} gehört jetzt dir.`);
  return true;
}
/** Goes on with a ticket: starts its stopwatch and opens it. */
export async function startOn(t) {
  await api('POST', `/tickets/${t.id}/watch`, {});
  await loadWatches();
  toast(`Stoppuhr für ${t.number} läuft.`);
  go(`/tickets/${t.id}`);
}

/** The bar for changing several tickets at once. Returns what draws it anew. */
function bulk(page, users, done) {
  const el = page.querySelector('[data-bulk]'), picked = () => [...page.querySelectorAll('[data-pick]:checked')].map((x) => Number(x.dataset.pick)), plan = can('plan');
  const draw = () => {
    const n = picked().length;
    el.hidden = !n;
    if (!n || el.firstElementChild) { const b = el.querySelector('b'); if (b) b.textContent = n === 1 ? 'Ein Ticket' : `${n} Tickets`; return; }
    el.innerHTML = html`<form class="pk-filters"><b>${n === 1 ? 'Ein Ticket' : `${n} Tickets`}</b>
      <select class="pk-input" name="status" aria-label="Neuer Status">${c.options([['', 'Status …'], ...c.statuses], '')}</select>
      <select class="pk-input" name="assignee" aria-label="Neuer Zuständiger">${c.options([['', 'Zuständig …'], ['0', 'Niemand'], ...users.filter((u) => u.active && (plan || u.id === state.user.id)).map((u) => [u.id, u.name])], '')}</select>
      ${plan ? html`<select class="pk-input" name="priority" aria-label="Neue Priorität">${c.options([['', 'Priorität …'], ...c.priorities], '')}</select>` : ''}
      <button type="submit" class="pk-btn">Ändern</button></form>`;
    c.onSubmit(el.querySelector('form'), async (f) => {
      const r = await api('POST', '/tickets/bulk', { ids: picked(), status: f.status, priority: f.priority || '', assignee: f.assignee === '' ? null : Number(f.assignee) });
      if (r.changed) toast(r.changed === 1 ? 'Ein Ticket geändert.' : `${r.changed} Tickets geändert.`);
      el.innerHTML = '';
      await done();
      if (r.refused.length) await dialog({ title: 'Nicht alles ging', body: html`<div class="pk-form__wide"><p>Diese Tickets sind, wie sie waren:</p><ul class="pk-bullets">${r.refused.map((x) => html`<li>${x}</li>`)}</ul></div>` });
    });
  };
  page.addEventListener('change', (e) => {
    if (e.target.matches('[data-pick-all]')) page.querySelectorAll('[data-pick]').forEach((x) => { x.checked = e.target.checked; });
    if (e.target.matches('[data-pick], [data-pick-all]')) { e.stopPropagation(); draw(); }
  });
  return draw;
}

/** The form of a ticket, new or existing. */
export async function editTicket(t, preset = {}) {
  const [customers, users, models] = await Promise.all([api('GET', '/customers'), api('GET', '/users'), t ? [] : api('GET', '/templates')]);
  const v = t || { priority: 'normal', status: 'new', assignee_id: can('plan') ? 0 : state.user.id, ...preset }, plan = can('plan');
  return dialog({
    title: t ? `${t.number} bearbeiten` : 'Neues Ticket', wide: true, button: t ? 'Speichern' : 'Anlegen',
    body: html`${models.length ? field('Vorlage', select('template', [['', 'Ohne Vorlage'], ...models.map((x) => [x.id, x.name, x.service])], ''), { wide: true }) : ''}${field('Titel', input('title', v.title, { required: true, maxlength: 200, placeholder: 'Was ist zu tun?' }), { required: true, wide: true })}
      ${field('Kunde', select('customer_id', [['0', 'Noch nicht zugeordnet'], ...customers.filter((x) => !x.archived || x.id === v.customer_id).map((x) => [x.id, x.name, x.number])], v.customer_id || 0))}
      ${field('Zuständig', select('assignee_id', [['0', 'Niemand'], ...users.filter((u) => plan ? u.active || u.id === v.assignee_id : u.id === state.user.id || u.id === v.assignee_id).map((u) => [u.id, u.name])], v.assignee_id || 0), { help: plan ? '' : 'Andere Personen ordnet die Disposition zu.' })}
      ${field('Beschreibung', area('description', v.description, { rows: 5 }), { wide: true })}
      ${field('Priorität', select('priority', c.priorities, v.priority, { disabled: !!t && !plan }))}${field('Fällig am', input('due', v.due, { type: 'date', disabled: !!t && !plan }))}
      ${field('Ansprechpartner', (id) => html`<input class="pk-input" id="${id}" name="contact" value="${v.contact}" list="tk-people" autocomplete="off"><datalist id="tk-people"></datalist>`)}${field('Telefon', input('phone', v.phone, { type: 'tel' }))}
      ${field('E-Mail', input('email', v.email, { type: 'email' }), { wide: true })}${state.settings.portal_on ? check('hidden', 'Im Kundenportal verbergen', v.hidden, 'Sonst sieht der Kunde dort Titel, Status, Termine und den Schriftwechsel. Notizen und Beschreibung sieht er nie, Zeiten nur in unterschriebenen Arbeitsberichten.') : ''}`,
    ready: (el) => {
      const form = el.querySelector('form');
      form.elements.title.focus();
      let filled = {}; // what the template wrote may go again, what somebody typed stays
      form.elements.template?.addEventListener('change', () => {
        const x = models.find((one) => String(one.id) === form.elements.template.value) || { title: '', description: '', priority: 'normal' };
        for (const k of ['title', 'description', 'priority']) {
          const e = form.elements[k];
          if (k !== 'priority' && e.value && e.value !== filled[k]) continue;
          e.value = filled[k] = x[k];
          e.dispatchEvent(new Event(k === 'priority' ? 'change' : 'input', { bubbles: true }));
        }
      });
      // the contact of the customer, as long as nothing else was typed
      form.elements.customer_id.addEventListener('change', async () => {
        // somebody of the customer before does not go along
        if (people.some((p) => p.name === form.elements.contact.value && p.email === form.elements.email.value)) for (const k of ['contact', 'phone', 'email']) form.elements[k].value = '';
        await offer();
        const x = people.find((p) => p.source === 'main');
        if (x) for (const [k, v] of [['contact', x.name], ['phone', x.phone], ['email', x.email]]) if (!form.elements[k].value) form.elements[k].value = v;
      });
      let people = [];
      const offer = async () => {
        const id = Number(form.elements.customer_id.value);
        people = id ? await personsOf(id).catch(() => []) : [];
        el.querySelector('#tk-people').innerHTML = html`${people.filter((p) => p.name).map((p) => html`<option value="${p.name}">${p.role || p.email || p.phone}</option>`)}`;
      };
      offer().catch(oops);
      form.elements.contact.addEventListener('input', (e) => { // somebody we know brings phone and address along
        const p = people.find((one) => one.name === e.target.value);
        if (p) for (const k of ['phone', 'email']) form.elements[k].value = p[k];
      });
    },
    save: async (f) => {
      const body = { ...v, ...f, customer_id: Number(f.customer_id), assignee_id: Number(f.assignee_id) };
      if (t) { await api('PUT', `/tickets/${t.id}`, body); toast('Gespeichert.'); if (can('catalog') && body.customer_id && body.customer_id !== t.customer_id && body.email) setTimeout(() => rememberSender(body.email, customers.find((x) => x.id === body.customer_id)).catch(oops)); reload(); } else { const { id } = await api('POST', '/tickets', { ...body, template_id: Number(f.template || 0) }); toast('Ticket angelegt.'); go(`/tickets/${id}`); }
    },
  });
}

// domains that belong to everybody: only the single address can say who the customer is
const shared = /(^|\.)(gmail|googlemail|gmx|web|t-online|outlook|hotmail|live|msn|icloud|me|mac|yahoo|aol|freenet|posteo|mailbox|proton|protonmail|arcor|vodafone|1und1|online)\.[a-z.]+$/;

/** After a ticket got its customer: shall mails from there always be theirs? */
async function rememberSender(email, customer) {
  const address = email.toLowerCase(), domain = address.split('@')[1] || '';
  const known = `${customer?.email || ''},${customer?.mail_match || ''}`.toLowerCase().split(/[\s,;]+/);
  if (!customer || known.includes(address) || known.includes(domain) || known.includes('@' + domain)) return;
  await dialog({
    title: 'Absender merken?', button: 'Merken',
    body: html`<p class="pk-form__wide">Neue E-Mails von hier gehören dann gleich zu <b>${customer.name}</b>.</p>${field('Merken', select('sender', [...(shared.test(domain) ? [] : [[domain, `Alle von ${domain}`]]), [address, `Nur ${address}`]], ''), { wide: true })}`,
    save: async (f) => { await api('POST', `/customers/${customer.id}/senders`, f); toast('Absender gemerkt.'); },
  });
}

const rule = () => `Berechnet wird im Takt „${c.nameIn(c.intervals, state.settings.interval)}“, zusammengefasst: ${c.nameIn(c.groupings, state.settings.grouping)}. Kunde und Leistung können davon abweichen.`;

/** The service a new time most likely belongs to: the first without any, else the latest. */
const nextService = (d) => { const mine = d.positions.filter((p) => p.unit === 'hour'); return mine.find((p) => !p.times.length) || mine.at(-1); };
/** What is planned for a service, as the text of its first time. */
const planned = (p) => p && !p.times.length ? p.note : '';

/** The form of a time. ticket: a detail, or nothing to choose one first; time: an existing one. */
/** The services a time can belong to: those of the ticket, then the catalog. */
function serviceOptions(d, services, chosen) {
  const mine = d.positions.filter((p) => p.unit === 'hour'), known = new Set(mine.map((p) => p.service_id)), others = services.filter((s) => s.unit === 'hour' && !s.archived && !known.has(s.id));
  return html`${chosen ? '' : html`<option value="">Bitte wählen</option>`}
      ${mine.length ? html`<optgroup label="In diesem Ticket">${c.options(mine.map((p) => { const what = p.note.replace(/\s+/g, ' ').trim(); return [`p${p.id}`, what.length > 70 ? `${what.slice(0, 70)} …` : what || p.name, what ? p.name : '']; }), chosen)}</optgroup>` : ''}
      ${others.length ? html`<optgroup label="Neu aus dem Katalog">${c.options(others.map((s) => [`s${s.id}`, s.name]))}</optgroup>` : ''}`;
}

const newOnes = 'new';
/** Choosing a ticket, or making a new one right there. list: the tickets to offer. */
export function ticketChoice(list, customers, done) {
  if (!can('work', 'plan')) return field('Ticket', select('ticket', [['', 'Bitte wählen'], ...list.map((t) => [t.id, `${t.number} ${t.title}`, t.customer])], '', { required: true, 'data-pk-search': 'ja' }), { required: true, wide: true });
  return html`${field('Ticket', select('ticket', [['', 'Bitte wählen'], [newOnes, 'Neues Ticket anlegen'], ...list.map((t) => [t.id, `${t.number} ${t.title}`, [t.customer, t.status === 'done' ? 'erledigt' : ''].filter(Boolean).join(', ')])], '', { required: true, 'data-pk-search': 'ja' }), { required: true, wide: true })}
    <fieldset class="pk-group pk-form__wide" data-newticket hidden><legend>Neues Ticket</legend><div class="pk-form">${field('Titel', input('new_title', '', { maxlength: 200, placeholder: 'Was war zu tun?' }), { wide: true })}
      ${field('Kunde', select('new_customer', [['0', 'Noch nicht zugeordnet'], ...customers.filter((x) => !x.archived).map((x) => [x.id, x.name, x.number])], 0, { 'data-pk-search': 'ja' }), { wide: true })}
      ${done ? check('new_done', 'Ist schon erledigt', true) : ''}</div></fieldset>`;
}
/** Shows the fields of a new ticket when it is chosen. */
export const onTicketChoice = (form, changed) => form.elements.ticket?.addEventListener('change', () => {
  const fresh = form.elements.ticket.value === newOnes, box = form.querySelector('[data-newticket]');
  if (box) { box.hidden = !fresh; form.elements.new_title.required = fresh; if (fresh) form.elements.new_title.focus(); }
  changed?.(fresh);
});
/** What was typed for a new ticket, null if an existing one is chosen. */
export function newTicket(f, assignee = state.user.id) {
  if (f.ticket !== newOnes) return null;
  if (!f.new_title) throw new c.Problem('Bitte prüfe die Eingaben.', { new_title: 'Bitte einen Titel eingeben.' });
  return { title: f.new_title, customer_id: Number(f.new_customer), assignee_id: assignee, priority: 'normal' };
}

export async function recordTime({ ticket, time, position, preset = {} }) {
  const [services, users, open, late, customers] = await Promise.all([api('GET', '/services'), can('judge') ? api('GET', '/users') : [], ...(ticket ? [[], [], []] : [api('GET', '/tickets?asleep=1'), api('GET', '/tickets?state=done'), api('GET', '/customers')])]);
  open.push(...late.slice(0, 100)); // what was forgotten often belongs to something that is done
  if (!ticket && !open.length && !can('work', 'plan')) throw new c.Problem('Es gibt kein offenes Ticket.');
  const now = new Date(), start = time?.start || preset.start || '', end = time ? c.until(time) : preset.end || '';
  const serviceList = (d) => { const next = nextService(d); return serviceOptions(d, services, time ? `p${time.position_id}` : position ? `p${position.id}` : next ? `p${next.id}` : ''); };
  return dialog({
    title: time ? 'Zeit bearbeiten' : 'Zeit eintragen', wide: true, button: time ? 'Speichern' : 'Eintragen',
    body: html`${ticket ? '' : ticketChoice(open, customers, true)}
      ${field('Leistung', (id) => html`<select class="pk-input" id="${id}" name="position_id" required${ticket ? '' : ' disabled'}>${ticket ? serviceList(ticket) : html`<option value="">Zuerst das Ticket wählen</option>`}</select>`, { required: true, wide: true })}
      <div class="pk-form__wide tk-when ${time?.pause ? 'tk-when--4' : ''}">${field('Datum', input('day', time?.day || preset.day || c.isoDay(now), { type: 'date', required: true }), { required: true })}
      ${field('Von', input('start', start, { type: 'time', required: true }), { required: true })}${field('Bis', input('end', end, { type: 'time', required: true }), { required: true })}${time?.pause ? field('Pause (Min.)', input('pause', time?.pause || 0, { type: 'number', min: 0, max: 1440 })) : ''}</div>
      ${field('Was wurde gemacht?', area('note', time ? time.note : planned(position || (ticket && nextService(ticket))) || preset.note || '', { rows: 3 }), { wide: true })}
      ${polishButton()}
      ${can('judge') ? field('Techniker', select('user_id', users.filter((u) => u.active || u.id === time?.user_id).map((u) => [u.id, u.name]), time?.user_id || state.user.id), { wide: true }) : ''}
      ${can('judge') ? check('billable', 'Berechnen', time ? time.billable : true, 'Ohne Häkchen steht die Zeit auf dem Arbeitsbericht, wird aber nicht übergeben.') : ''}
      <p class="pk-help pk-form__wide" data-rule>${rule()}</p>`,
    ready: (el) => {
      const form = el.querySelector('form'), hint = el.querySelector('[data-rule]');
      polish(form, () => ticket?.id || form.elements.ticket.value);
      onTicketChoice(form, async (fresh) => {
        const s = form.elements.position_id;
        if (!form.elements.ticket.value) return;
        const button = form.querySelector('[data-polish]');
        if (button) button.hidden = fresh; // it wants to know what the ticket is about
        try { const d = fresh ? { positions: [] } : await api('GET', `/tickets/${form.elements.ticket.value}`); s.innerHTML = serviceList(d); s.disabled = false; if (!form.elements.note.value) form.elements.note.value = planned(nextService(d)); } catch (e) { oops(e); }
      });
      form.addEventListener('change', () => {
        const [a, b] = ['start', 'end'].map((k) => form.elements[k].value.split(':').map(Number));
        if (a.length < 2 || b.length < 2) { hint.textContent = rule(); return; }
        const m = b[0] * 60 + b[1] - a[0] * 60 - a[1];
        hint.textContent = `Gearbeitet: ${hours(Math.max(0, (m < 0 ? m + 1440 : m) - Number(form.elements.pause?.value || 0)))}${m < 0 ? ', bis zum nächsten Tag' : ''}. ${rule()}`;
      });
    },
    save: async (f) => {
      const made = !ticket && newTicket(f, Number(f.user_id || state.user.id));
      if (made) {
        if (!can('plan') && made.assignee_id !== state.user.id) made.assignee_id = 0;
        const { id } = await api('POST', '/calls', { ...made, later: true, solved: f.new_done, service_id: Number(f.position_id.slice(1)), day: f.day, start: f.start, end: f.end, pause: Number(f.pause || 0), work: f.note, user_id: Number(f.user_id || 0), no_charge: f.billable === false });
        toast(`${(await api('GET', `/tickets/${id}`)).number} angelegt, Zeit eingetragen.`);
        return;
      }
      const body = { ...f, pause: Number(f.pause || 0), user_id: Number(f.user_id || 0), [f.position_id[0] === 's' ? 'service_id' : 'position_id']: Number(f.position_id.slice(1)) };
      if (f.position_id[0] === 's') delete body.position_id;
      if (time) await api('PUT', `/times/${time.id}`, body); else await api('POST', `/tickets/${ticket?.id || f.ticket}/times`, body);
      toast(time ? 'Gespeichert.' : 'Zeit eingetragen.');
    },
  });
}

const polishButton = () => state.settings.ai_polish ? html`<div class="pk-actions pk-form__wide tk-polish"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-polish>${icon('sparkles')} Ausformulieren</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-raw hidden>Mein Text zurück</button></div>` : '';
/** Lets the AI make a sentence of the keywords in the field "note". */
function polish(form, ticket) {
  const go = form.querySelector('[data-polish]'), back = form.querySelector('[data-raw]'), note = form.elements.note;
  if (!go) return;
  let mine = '';
  const put = (v) => { note.value = v; note.dispatchEvent(new Event('input', { bubbles: true })); };
  go.addEventListener('click', async () => {
    form.querySelector('[data-note]')?.remove();
    go.disabled = true;
    try {
      if (!ticket()) throw new c.Problem('Wähle zuerst das Ticket.');
      const text = note.value, r = await api('POST', `/tickets/${ticket()}/polish`, { text });
      mine = text;
      put(r.text);
      back.hidden = false;
    } catch (error) { c.showProblem(form, error); } finally { go.disabled = false; }
  });
  back.addEventListener('click', () => { put(mine); back.hidden = true; });
}

async function editPosition(ticket, p) {
  const [services, users] = p ? [[], []] : await Promise.all([api('GET', '/services').then((l) => l.filter((s) => !s.archived)), can('judge') ? api('GET', '/users') : []]);
  let rows = 0;
  // one time; its fields end in the number of the row
  const row = (date = c.isoDay(new Date())) => { const n = rows++; return html`<div class="tk-row" data-row="${n}"><div class="tk-when">${field('Datum', input(`day:${n}`, date, { type: 'date' }))}${field('Von', input(`start:${n}`, '', { type: 'time' }))}${field('Bis', input(`end:${n}`, '', { type: 'time' }))}</div>
    <div class="tk-row__text">${field('Was wurde gemacht?', input(`note:${n}`, '', { maxlength: 5000 }))}<button type="button" class="pk-iconbtn pk-iconbtn--red" data-remove aria-label="Diese Zeit entfernen">${icon('trash')}</button></div></div>`; };
  return dialog({
    title: p ? 'Leistung bearbeiten' : 'Leistung hinzufügen', button: p ? 'Speichern' : 'Hinzufügen', wide: !p,
    body: html`${p ? field('Name', input('name', p.name, { required: true }), { required: true, wide: true })
      : field('Leistung', select('service_id', [['', 'Bitte wählen'], ...services.map((s) => [s.id, s.name, s.unit === 'hour' ? 'nach Zeit' : 'pauschal'])], '', { required: true }), { required: true, wide: true })}
      ${field('Worum geht es?', input('note', p?.note, { maxlength: 5000, placeholder: 'zum Beispiel: VMs auf den neuen Server übertragen' }), { wide: true, help: 'Gilt für die ganze Leistung. Was du an welchem Tag gemacht hast, schreibst du zu jeder Zeit.' })}
      <div data-flat${p?.unit === 'flat' ? '' : html` hidden`}>${field('Anzahl', input('quantity', p?.unit === 'flat' ? c.plainAmount(p.quantity) : '1', { inputmode: 'decimal' }))}</div>
      ${p?.unit === 'hour' ? field('Takt', select('interval', [['0', 'Allgemeiner Takt'], ...c.intervals], p.interval)) : ''}
      ${p ? '' : html`<fieldset class="pk-group pk-form__wide" data-times hidden><legend>Zeiten</legend><div class="pk-stack" data-rows>${row()}</div>
        <div class="pk-actions tk-more"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-more>${icon('plus')} Weitere Zeit</button><span class="pk-help" data-sum></span></div>
        ${users.length > 1 ? field('Techniker', select('user_id', users.filter((u) => u.active).map((u) => [u.id, u.name]), state.user.id)) : ''}</fieldset>`}
      ${can('judge') ? check('billable', 'Berechnen', p ? p.billable : true) : ''}`,
    ready: (el) => {
      if (p) return;
      const form = el.querySelector('form'), list = el.querySelector('[data-rows]'), sum = el.querySelector('[data-sum]');
      const count = () => {
        const all = timesOf(form).map((t) => minutesBetween(t.start, t.end)).filter((m) => m !== null);
        sum.textContent = all.length ? `${hours(all.reduce((n, m) => n + m, 0))} in ${all.length === 1 ? 'einer Zeit' : `${all.length} Zeiten`}` : 'Du kannst die Zeiten auch leer lassen und später eintragen.';
      };
      count();
      form.addEventListener('change', count);
      form.elements.service_id.addEventListener('change', () => {
        const s = services.find((x) => String(x.id) === form.elements.service_id.value);
        el.querySelector('[data-flat]').hidden = s?.unit !== 'flat';
        el.querySelector('[data-times]').hidden = s?.unit !== 'hour';
      });
      el.querySelector('[data-more]').addEventListener('click', () => {
        const last = list.lastElementChild?.dataset.row;
        list.insertAdjacentHTML('beforeend', row(last ? form.elements[`day:${last}`].value : undefined));
        list.lastElementChild.scrollIntoView({ block: 'nearest' });
        form.elements[`start:${list.lastElementChild.dataset.row}`].focus();
      });
      list.addEventListener('click', (e) => { const b = e.target.closest('[data-remove]'); if (b) { b.closest('[data-row]').remove(); if (!list.children.length) list.innerHTML = row(); count(); } });
    },
    save: async (f, el) => {
      const body = { ...p, name: f.name, note: f.note, billable: f.billable, quantity: c.decimal(f.quantity || '1', 3, 'quantity'), interval: Number(f.interval || 0), service_id: Number(f.service_id || p?.service_id || 0) };
      delete body.times;
      if (p) { await api('PUT', `/positions/${p.id}`, body); toast('Gespeichert.'); return; }
      const hourly = services.find((s) => s.id === body.service_id)?.unit === 'hour', times = hourly ? timesOf(el.querySelector('form')) : [];
      try {
        await api('POST', `/tickets/${ticket.id}/positions`, { ...body, user_id: Number(f.user_id || 0), times });
      } catch (error) { // the server counts the times it got, the form its rows
        if (error.fields) error.fields = Object.fromEntries(Object.entries(error.fields).map(([k, v]) => { const [name, i] = k.split(':'); return [i ? `${name}:${times[i].row}` : k, v]; }));
        throw error;
      }
      toast(times.length ? `Leistung mit ${times.length === 1 ? 'einer Zeit' : `${times.length} Zeiten`} hinzugefügt.` : 'Leistung hinzugefügt.');
    },
  });
}
/** The times of the form; a row without start, end and text was not meant. */
const timesOf = (form) => [...form.querySelectorAll('[data-row]')].map(({ dataset: { row } }) => ({ row, ...Object.fromEntries(['day', 'start', 'end', 'note'].map((k) => [k, form.elements[`${k}:${row}`].value.trim()])) })).filter((t) => t.start || t.end || t.note);
const minutesBetween = (start, end) => { if (!start || !end) return null; const [a, b] = [start, end].map((t) => { const [h, m] = t.split(':').map(Number); return h * 60 + m; }); return b < a ? b - a + 1440 : b - a; };

async function editMaterial(ticket, m) {
  let chosen = m || null;
  return dialog({
    title: m ? 'Material bearbeiten' : 'Material hinzufügen', button: m ? 'Speichern' : 'Hinzufügen',
    body: html`${m ? '' : html`<div class="pk-field pk-form__wide"><label class="pk-label" for="m-search">Artikel suchen</label><input class="pk-input" id="m-search" type="search" autocomplete="off" placeholder="Nummer oder Bezeichnung"><ul class="tk-results" data-results></ul>
      <span class="pk-help">Nicht dabei? Trage die Bezeichnung einfach selbst ein.</span></div>`}
      ${field('Bezeichnung', input('name', m?.name, { required: true }), { required: true, wide: true })}
      <div class="pk-form__wide pk-grid" style="--pk-min: 80px">${field('Menge', input('quantity', m ? c.plainAmount(m.quantity) : '1', { inputmode: 'decimal', required: true }), { required: true })}
      ${field('Einheit', input('unit', m?.unit || 'Stk.', { required: true }), { required: true })}</div>
      ${field('Notiz', input('note', m?.note, { placeholder: 'Zum Beispiel die Seriennummer' }), { wide: true })}${can('judge') ? check('billable', 'Berechnen', m ? m.billable : true) : ''}`,
    ready: (el) => {
      if (m) return;
      const form = el.querySelector('form'), results = el.querySelector('[data-results]'), search = el.querySelector('#m-search');
      let found = [], run = 0;
      const draw = async () => {
        const mine = ++run, d = await api('GET', '/materials?q=' + encodeURIComponent(search.value));
        if (mine !== run) return;
        found = d.items.slice(0, 30);
        results.innerHTML = found.length ? html`${found.map((a) => html`<li><button type="button" data-id="${a.id}" aria-pressed="${chosen?.id === a.id}"><span>${a.name}<small>${a.number}</small></span><span class="tk-num">${a.unit}</span></button></li>`)}` : html`<li><p>Kein Artikel gefunden.</p></li>`;
      };
      search.addEventListener('input', c.later(() => draw().catch(oops), 200));
      results.addEventListener('click', (e) => {
        const b = e.target.closest('[data-id]');
        if (!b) return;
        chosen = found.find((a) => String(a.id) === b.dataset.id);
        for (const k of ['name', 'unit']) { form.elements[k].value = chosen[k]; form.elements[k].dispatchEvent(new Event('input', { bubbles: true })); }
        results.querySelectorAll('button').forEach((x) => x.setAttribute('aria-pressed', x === b));
        form.elements.quantity.focus();
        form.elements.quantity.select();
      });
      search.focus();
      draw().catch(oops);
    },
    save: async (f) => {
      const body = { ...f, quantity: c.decimal(f.quantity, 3, 'quantity') };
      if (m) await api('PUT', `/ticket-materials/${m.id}`, body);
      // a changed name is an entry of its own, no longer the article
      else await api('POST', `/tickets/${ticket.id}/materials`, { ...body, material_id: chosen && chosen.name === f.name && chosen.unit === f.unit ? chosen.id : 0 });
      toast(m ? 'Gespeichert.' : 'Material hinzugefügt.');
    },
  });
}

/** What a ticket hands over: rounded times and quantities. */
export function billTable(bill) {
  return html`<table class="tk-sum"><tbody>${bill.lines.map((l) => html`<tr><td>${l.name}${l.kind === 'hour' ? html`<small>${hours(l.worked)} gearbeitet${l.interval > 1 ? `, im ${l.interval}-Minuten-Takt` : ''}</small>` : l.number ? html`<small>${l.number}</small>` : ''}</td><td>${l.kind === 'hour' ? hours(l.billed) : `${amount(l.quantity)} ${l.kind === 'flat' ? '×' : l.unit}`}</td></tr>`)}
    <tr class="tk-total"><td>Zeit gesamt</td><td>${hours(bill.billed)}</td></tr></tbody></table>`;
}

/** A part of the ticket with nothing in it yet: one line, until there is something to show. */
const closed = (title, action, label, more = '') => html`<section class="pk-panel tk-closed"><h2 class="pk-panel__title">${title}</h2><div class="pk-actions tk-clockwork">${more}<button type="button" class="pk-link" data-act="${action}">${label}</button></div></section>`;

/** Ends a stopwatch from wherever it is shown: its time goes on a service of the ticket. Resolves to true if it is gone. */
export async function endWatch(w, ticket) {
  const [t, services] = await Promise.all([ticket || api('GET', `/tickets/${w.ticket_id}`), api('GET', '/services')]), next = t.positions.find((p) => p.id === w.position_id) || nextService(t);
  return stopWatch(w, serviceOptions(t, services, next ? `p${next.id}` : ''), planned(next), { button: polishButton, ready: polish });
}

const shownCards = 3; // of the services of a ticket; with more of them the older ones begin closed
const cards = new Map(); // which ones a person opened or closed, as long as the page is there

export async function detail(page, { params, title }) {
  const [t, users, customers, , similar, snippets, again] = await Promise.all([api('GET', `/tickets/${params[0]}`), api('GET', '/users'), api('GET', '/customers'), loadWatches(), api('GET', `/tickets/${params[0]}/similar`), api('GET', '/snippets'), api('GET', `/tickets/${params[0]}/again`)]);
  const [inProject, persons] = await Promise.all([projectPanel(t), t.customer_id ? personsOf(t.customer_id) : []]);
  const others = t.customer_id ? (await api('GET', `/tickets?customer=${t.customer_id}`)).filter((x) => x.id !== t.id) : [];
  const watch = watchOf(t.id), work = can('work', 'plan'), edits = can('work', 'plan', 'judge'), plan = can('plan');
  title(`${t.number} ${t.title}`);
  const customer = customers.find((x) => x.id === t.customer_id), locked = !!t.billed || !!t.merged_into || !edits, address = customer && [customer.street, `${customer.zip} ${customer.city}`.trim()].filter(Boolean).join(', ');
  // phone and address of the customer stand in only for the one they belong to, never for somebody else
  const theirs = !t.contact || !customer?.contact || t.contact.trim().toLowerCase() === customer.contact.trim().toLowerCase();
  const phone = t.phone || (theirs ? customer?.phone : ''), mail = t.email || (theirs ? customer?.email : '');
  const act = (name, id, label, symbol, red) => html`<button type="button" class="pk-iconbtn ${red ? 'pk-iconbtn--red' : ''}" data-act="${name}" data-id="${id}" aria-label="${label}" data-pk-tip="${label}">${icon(symbol)}</button>`;
  const days = (p) => new Set(p.times.map((x) => x.day)).size;
  const free = html`<span class="pk-badge">Nicht berechnet</span>`;
  // who to reach, and how: a click calls, or begins an answer here
  const lower = (v) => v.replace(/^(Heute|Gestern)/, (w) => w.toLowerCase()), contact = t.contact || customer?.contact, person = personIn(persons, t);
  const reach = contact || phone || mail || customer?.note || t.customer_id ? html`<section class="pk-panel pk-stack tk-reach">${work && !locked && t.customer_id ? personMenu(persons, contact || mail || 'Ansprechpartner wählen', person || !(contact || mail)) : html`<h2 class="pk-panel__title">${contact || 'Kontakt'}</h2>`}${person?.role ? html`<p class="pk-muted">${person.role}</p>` : ''}
      ${phone ? html`<a class="pk-btn pk-btn--plain" href="${callLink(phone)}" aria-label="${phone} anrufen">${icon('phone')}<span>${phone}</span></a>` : ''}
      ${!mail ? '' : work && !locked && state.settings.smtp_on ? html`<button type="button" class="pk-btn pk-btn--plain" data-answer="${mail}" aria-label="An ${mail} schreiben">${icon('mail')}<span>${mail}</span></button>` : html`<a class="pk-btn pk-btn--plain" href="mailto:${encodeURIComponent(mail).replace('%40', '@')}?subject=${encodeURIComponent(`[${t.number}] ${t.title}`)}">${icon('mail')}<span>${mail}</span></a>`}
      ${address && t.status === 'done' ? html`<p>${address}</p>` : ''}${customer?.note ? html`<p class="tk-text pk-muted">${customer.note}</p>` : ''}</section>` : '';
  // what else is open there: one line, the list itself is on the page of the customer
  const pressing = others.filter((x) => x.priority === 'urgent').length;
  const also = others.length ? html`<a class="pk-panel tk-also" href="/customers/${t.customer_id}">${icon('list')}<span>${others.length === 1 ? 'Noch ein offenes Ticket' : `Noch ${others.length} offene Tickets`} bei diesem Kunden</span>${pressing ? html`<span class="pk-badge tk-urgent">${pressing} dringend</span>` : ''}${icon('arrow-right')}</a>` : '';
  // a card for each service: what the work was, how long it took, and every time with what was done
  const hourly = (p) => p.unit === 'hour', total = (p) => p.times.reduce((n, x) => n + x.minutes, 0);
  const latest = (p) => hourly(p) && !p.times.length ? '9' : p.times.reduce((v, x) => { const at = `${x.day} ${x.start}`; return at > v ? at : v; }, ''); // one without a time still waits for it
  const folding = t.positions.length > shownCards, fresh = new Set(t.positions.slice().sort((a, b) => latest(b).localeCompare(latest(a))).slice(0, shownCards));
  const card = (p) => {
    const count = p.times.length, facts = [hourly(p) && count ? `${count === 1 ? 'eine Zeit' : `${count} Zeiten`}${days(p) > 1 ? ` an ${days(p)} Tagen` : ''}` : ''].filter(Boolean);
    const head = html`<div><b class="tk-card__title">${p.note || p.name}</b><div class="tk-card__facts">${p.note ? html`<span class="pk-badge pk-badge--blue">${p.name}</span>` : ''}${p.billable ? '' : free}${facts.map((v) => html`<small>${v}</small>`)}</div></div>
      <span class="tk-card__sum">${!hourly(p) ? `${amount(p.quantity)} ×` : count ? hours(total(p)) : html`<small>noch keine Zeit</small>`}</span>`;
    const body = html`${count ? html`<ul class="tk-runs">${p.times.map((x, i) => html`<li><span class="tk-num ${i && p.times[i - 1].day === x.day ? 'tk-same' : ''}">${day(x.day).slice(0, 6)}</span><span class="tk-num">${x.start}–${c.until(x)}</span>
          <span class="tk-runs__what">${x.note || html`<span class="pk-muted">Kein Kommentar</span>`} ${x.user_id === state.user.id && !x.pause ? '' : html`<small>${[x.user_id === state.user.id ? '' : x.user, x.pause ? `${x.pause} Min. Pause` : ''].filter(Boolean).join(', ')}</small>`} ${x.billable ? '' : free}</span>
          <span class="pk-actions">${locked || !(can('judge') || x.user_id === state.user.id) ? '' : html`${act('edit-time', x.id, 'Zeit bearbeiten', 'pencil')}${act('delete-time', x.id, 'Zeit löschen', 'trash', true)}`}</span><b class="tk-num">${hours(x.minutes).replace(' Std.', '')}</b></li>`)}</ul>` : ''}
      ${locked ? '' : html`<div class="tk-card__foot">${hourly(p) ? html`<button type="button" class="${count ? 'pk-link' : 'pk-btn pk-btn--plain pk-btn--small'}" data-act="time" data-id="${p.id}">${icon(count ? 'plus' : 'clock')} Zeit eintragen</button>${work ? watchButtons(watchOf(t.id, p.id), p.id) : ''}` : ''}<span class="pk-actions">${can('plan', 'judge') ? act('edit-service', p.id, 'Leistung bearbeiten', 'pencil') : ''}${count ? '' : act('delete-service', p.id, 'Leistung löschen', 'trash', true)}</span></div>`}`;
    return folding ? html`<details class="tk-card" data-card="${p.id}"${cards.get(p.id) ?? (fresh.has(p) || !!watchOf(t.id, p.id)) ? html` open` : ''}><summary class="tk-card__head">${head}${icon('chevron-down')}</summary>${body}</details>` : html`<div class="tk-card"><div class="tk-card__head">${head}</div>${body}</div>`;
  };
  const clockwork = work && !locked ? watchButtons(watch) : ''; // the stopwatch stands where the times are
  // status, priority and who does it: in colour below the title, and to change on the spot
  const chip = (name, label, list, value) => html`<div class="tk-chip tk-chip--${name} tk-chip--${name}-${value || 'none'}">${select(name, list, value, { 'aria-label': label })(`tk-${name}`)}</div>`;
  const customerChoice = html`<span class="tk-customer ${t.customer_id ? '' : 'tk-customer--none'}" data-pk-tip="${t.customer_id ? 'Anderer Kunde' : ''}">${select('customer', [...(t.customer_id ? [] : [['', 'Kunde zuordnen']]), ...customers.filter((x) => !x.archived || x.id === t.customer_id).map((x) => [x.id, x.name, x.number])], t.customer_id || '', { 'aria-label': 'Kunde des Tickets' })('tk-customer')}</span>`;
  const standing = html`${locked || !work ? c.statusBadge(t) : chip('status', 'Status', c.statuses, t.status)}
    ${locked || !plan ? c.priorityBadge(t) || html`<span class="pk-badge">${c.nameIn(c.priorities, t.priority)}</span>` : chip('priority', 'Priorität', c.priorities.slice().reverse(), t.priority)}
    ${locked || !plan ? html`<span class="pk-badge">${t.assignee || 'Niemand zuständig'}</span>${!work || locked ? '' : t.assignee_id === state.user.id ? html`<button type="button" class="pk-link" data-act="leave">Abgeben</button>` : html`<button type="button" class="pk-btn pk-btn--small" data-act="take">Übernehmen</button>`}`
    : chip('assignee_id', 'Zuständig', [['0', 'Niemand zuständig'], ...users.filter((u) => u.active || u.id === t.assignee_id).map((u) => [u.id, u.name])], t.assignee_id)}
    ${respondBadge(t)}${snoozeBadge(t)}`;
  page.innerHTML = html`
  <div class="pk-pagehead tk-head tk-head--${t.status}"><div><a class="pk-back" href="/tickets">${icon('back')} Tickets</a><h1><span class="tk-number">${t.number}</span> ${t.title}</h1><p class="tk-facts">${t.customer ? html`<a class="pk-link" href="/customers/${t.customer_id}">${t.customer}</a>` : ''}${locked || !work ? t.customer ? '' : 'Noch keinem Kunden zugeordnet' : customerChoice}${t.hidden ? ' · im Kundenportal verborgen' : ''}${t.due ? html` · fällig ${dueText(t)}` : ''} · <span>angelegt ${lower(when(t.created))}${{ ai: ' von der KI', mail: ' aus einer E-Mail', alert: ' von PK95 Monitoring', plan: ' aus dem Wartungsplan', project: ' für ein Projekt', call: ' aus einem Anruf', portal: ' im Kundenportal' }[t.source] || ''}</span>${t.responded && t.respond_by ? html` · <span>reagiert ${lower(when(t.responded))}, ${t.responded <= t.respond_by ? 'rechtzeitig' : 'zu spät'}</span>` : ''}</p>
      <form class="tk-standing" data-quick>${standing}</form></div>
    <div class="pk-actions">
      <details class="pk-menu"><summary class="pk-btn pk-btn--plain">Mehr ${icon('chevron-down')}</summary><div class="pk-menu__box"><a href="/tickets/${t.id}/report">${icon('pencil')} Arbeitsbericht</a>
        ${t.billed || t.merged_into ? html`<p>${t.billed ? 'Übergeben' : 'Zusammengeführt'}, nichts mehr zu ändern.</p>` : html`${work ? html`<button type="button" data-act="edit">${icon('pencil')} Bearbeiten</button>` : ''}${edits ? html`<button type="button" data-act="service">${icon('plus')} Leistung hinzufügen</button>` : ''}${work ? html`<button type="button" data-act="plan">${icon('clock')} Zeit einplanen</button>` : ''}${plan ? html`<button type="button" data-act="date">${icon('calendar')} Termin vereinbaren</button>` : ''}${work ? html`<button type="button" data-act="${t.project_id ? 'outproject' : 'inproject'}">${icon('rocket')} ${t.project_id ? 'Aus dem Projekt nehmen' : 'In ein Projekt aufnehmen'}</button>` : ''}${work && t.status !== 'done' ? html`<button type="button" data-act="snooze">${icon('moon')} ${t.snooze && t.snooze !== 'after' ? 'Wiedervorlage ändern' : 'Ruhen lassen bis …'}</button>` : ''}${work ? html`<button type="button" data-act="link">${icon('link')} Mit Ticket verknüpfen</button>` : ''}${plan ? html`<button type="button" data-act="merge">${icon('sync')} Zusammenführen mit …</button>` : ''}${isAdmin() ? html`<a href="/ai?ticket=${t.id}&amp;from=${c.isoDay(new Date(t.created * 1000))}&amp;to=${c.isoDay(new Date())}">${icon('sparkles')} KI-Aufrufe ansehen</a><hr><button type="button" class="red" data-act="delete">${icon('trash')} Löschen</button>` : ''}`}</div></details></div></div>
  ${t.merged_into ? html`<div class="pk-note"><div><b>Zusammengeführt mit ${t.merged_number}</b>Alles aus diesem Ticket steht jetzt dort. Antworten auf die alte Nummer kommen auch dort an.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/tickets/${t.merged_into}">Öffnen</a></div>` : ''}
  ${t.snooze === 'after' ? html`<div class="pk-note"><div><b>Noch nicht dran</b>Wartet auf ${t.snooze_note}. Danach ist dieses Ticket von selbst dran, oder schon früher, wenn sich der Kunde meldet.</div>${work && !locked ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="wake">Trotzdem anfangen</button>` : ''}</div>` : t.snooze ? html`<div class="pk-note"><div><b>Ruht bis ${c.weekday(t.snooze)}, ${day(t.snooze)}</b>${t.snooze_note ? `${t.snooze_note}. ` : ''}Meldet sich der Kunde früher, ist es sofort wieder dran.</div>${work && !locked ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="wake">Jetzt wieder dran</button>` : ''}</div>` : ''}
  ${!t.accepted && t.status !== 'done' ? html`<div class="pk-note pk-note--yellow"><div><b>Noch nicht geprüft</b>${plan ? 'Stimmen Kunde, Priorität und Zuständiger?' : 'Die Disposition hat dieses Ticket noch nicht angenommen.'}</div>${plan ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="accept">Annehmen</button>` : ''}</div>` : ''}
  ${!t.customer_id && !locked && work ? html`<div class="pk-note pk-note--yellow"><div><b>Wer ist der Kunde?</b>${t.email ? `${t.email} gehört zu keinem Kunden. ` : ''}Ordne das Ticket zu, damit Takt und Adresse stimmen.</div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="customer">Zuordnen</button></div>` : ''}
  ${t.merged_into || t.status === 'done' ? '' : repeated(again)}
  <div class="tk-ticket"><div class="pk-stack">
    <section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Beschreibung</h2></div><p class="tk-text">${t.description || html`<span class="pk-muted">Keine Beschreibung.</span>`}</p></section>
    ${!t.checklist.length ? (work && !locked ? closed('Checkliste', 'tasks', 'Punkte hinzufügen') : '') : html`<section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Checkliste <span class="pk-count pk-count--plain">${t.tasks_done} von ${t.tasks}</span></h2>${work && !locked ? html`<button type="button" class="pk-link" data-act="tasks">Punkte hinzufügen</button>` : ''}</div>
      <ul class="tk-checklist">${t.checklist.map((k) => html`<li><label class="pk-check"><input type="checkbox" data-task="${k.id}"${k.done ? html` checked` : ''}${locked || !work ? html` disabled` : ''}><span>${k.text}${k.done ? html`<small>${k.author}, ${when(k.done)}</small>` : ''}</span></label>${locked || !work ? '' : act('delete-task', k.id, 'Punkt entfernen', 'trash', true)}</li>`)}</ul></section>`}
    ${!t.positions.length ? (locked ? '' : closed('Leistungen und Zeiten', 'service', 'Leistung hinzufügen', clockwork)) : html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Leistungen und Zeiten</h2>${locked ? '' : html`<div class="pk-actions tk-clockwork">${clockwork}<button type="button" class="pk-link" data-act="service">Leistung hinzufügen</button></div>`}</div>
      <div class="tk-cards">${t.positions.map(card)}</div></section>`}
    ${!t.materials.length ? (locked ? '' : closed('Material', 'material', 'Material hinzufügen')) : html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Material</h2>${locked ? '' : html`<button type="button" class="pk-link" data-act="material">Material hinzufügen</button>`}</div>
      <div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Artikel</th><th class="pk-table__num">Menge</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
        ${t.materials.map((m) => html`<tr><td>${m.name} ${m.billable ? '' : free}<small>${[m.number, m.note].filter(Boolean).join(' · ')}</small></td><td data-label="Menge" class="pk-table__num">${amount(m.quantity)} ${m.unit}</td>
          <td class="pk-table__act">${locked ? '' : html`${act('edit-material', m.id, 'Material bearbeiten', 'pencil')}${act('delete-material', m.id, 'Material löschen', 'trash', true)}`}</td></tr>`)}</tbody></table></div></section>`}
    <section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Verlauf</h2></div>
      <div class="pk-segments" role="group" aria-label="Was möchtest du schreiben?" data-write${work ? '' : html` hidden`}><button type="button" value="note" aria-pressed="${!t.suggestion}">Interne Notiz</button><button type="button" value="reply" aria-pressed="${!!t.suggestion}">Antwort an den Kunden</button></div>
      <form class="pk-stack tk-write" data-note-form${t.suggestion ? html` hidden` : ''}>${field('Notiz', area('text', '', { rows: 2, required: true, placeholder: 'Was sollen die Kollegen wissen? Mit @Name sagst du jemandem Bescheid.' }))}<div class="pk-actions pk-actions--end"><button type="submit" class="pk-btn pk-btn--plain">Notiz speichern</button></div></form>
      ${state.settings.smtp_on ? html`<form class="pk-stack tk-write" data-reply-form${t.suggestion ? '' : html` hidden`}>
        ${t.suggestion ? html`<div class="pk-note" data-suggestion><div><b>${t.suggestion.kind === 'remind' ? 'Der Kunde hat noch nicht geantwortet' : 'Die KI schlägt eine Rückfrage vor'}</b>${t.suggestion.kind === 'remind' ? 'Die KI hat eine Erinnerung geschrieben. Schick sie ab, ändere oder verwirf sie.' : t.suggestion.missing ? html`Es fehlt noch:<ul class="pk-bullets">${t.suggestion.missing.split('\n').map((m) => html`<li>${m}</li>`)}</ul>` : 'Es fehlen noch Angaben.'}</div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-drop>Verwerfen</button></div>` : ''}
        <div class="pk-form">${field('An', input('to', t.suggestion?.to || mail, { type: 'email', required: true }), { required: true, wide: true })}<div class="pk-form__wide tk-cc">${field('CC', input('cc', '', { autocomplete: 'off', placeholder: 'Wer soll mitlesen? Mehrere mit Komma trennen.' }))}${persons.some((p) => p.email) ? html`<details class="pk-menu" data-cc><summary class="pk-btn pk-btn--plain">${icon('user')} Ansprechpartner</summary><div class="pk-menu__box">${persons.filter((p) => p.email).map((p) => html`<button type="button" data-copy="${p.email}"><span><b>${p.name || p.email}</b><small>${[p.role, p.email].filter(Boolean).join(' · ')}</small></span>${icon('check')}</button>`)}</div></details>` : ''}<small data-taken hidden></small></div>
          ${field('Betreff', input('subject', `[${t.number}] ${t.title}`, { required: true, maxlength: 300 }), { required: true, wide: true })}</div>
        ${snippets.length ? field('Textbaustein', select('snippet', [['', 'Einfügen …'], ...snippets.map((x) => [x.id, x.name])], '')) : ''}<input type="hidden" name="appointment">
        ${field('Text', area('text', t.suggestion?.text, { rows: 6, required: true, placeholder: state.settings.ai_reply ? 'Schreib selbst, oder nur Stichworte und lass die KI daraus einen Text machen.' : '' }), { required: true, help: state.settings.signature ? 'Die Signatur kommt beim Senden von selbst dazu.' : '' })}
        <div class="tk-quote" data-quote hidden>${check('quote', 'Nachricht des Kunden mitschicken', true, ' ')}<details class="pk-more"><summary>${icon('chevron-down')}Das geht mit</summary><div class="tk-text"></div></details></div>
        ${field('Anhänge', input('files', '', { type: 'file', multiple: true }))}
        ${t.status === 'waiting' || t.status === 'done' ? '' : check('wait', 'Danach wartet das Ticket auf den Kunden', !!t.suggestion, 'Kommt keine Antwort, kann die KI nach einigen Tagen eine Erinnerung vorbereiten.')}
        <div class="pk-actions pk-actions--end">${state.settings.ai_reply ? html`<button type="button" class="pk-btn pk-btn--plain" data-undo hidden>Mein Text zurück</button><button type="button" class="pk-btn pk-btn--plain" data-draft>${icon('sparkles')} KI-Entwurf</button>` : ''}<button type="submit" class="pk-btn">Senden</button></div></form>`
      : html`<div class="tk-write" data-reply-form hidden><div class="pk-note pk-note--yellow"><div><b>Antworten ist noch nicht eingerichtet</b>${isAdmin() ? 'Dafür braucht PK95 Ticket den Server, über den es E-Mails verschickt.' : 'Ein Administrator kann es unter Einstellungen, Postfach einschalten.'}</div>${isAdmin() ? html`<a class="pk-btn pk-btn--plain pk-btn--small" href="/settings/mailbox">Einrichten</a>` : ''}</div></div>`}
      <ul class="pk-list tk-log">${t.events.map((e) => html`<li data-event="${e.id}" class="tk-log--${byAI(e) ? 'ai' : e.kind}"><time>${when(e.created)}</time><div>${e.kind === 'event' ? e.text : e.kind === 'ai' ? entry(e, work && !locked) : e.kind === 'note' ? html`<p class="tk-text">${withNames(e.text, users)}</p>` : written(e.text)}${attachments(t, e)}<small>${e.author}</small></div>${e.kind === 'mail' || e.kind === 'portal' ? html`<span class="pk-actions"><span class="pk-badge pk-badge--blue">${e.kind === 'mail' ? 'E-Mail' : 'Portal'}</span>${work ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-answer="${e.id}">Antworten</button>` : ''}</span>` : e.kind === 'reply' ? html`<span class="pk-badge pk-badge--green">Antwort</span>` : byAI(e) ? html`<span class="pk-badge tk-badge--ai">KI</span>` : e.kind === 'note' ? html`<span class="pk-badge pk-badge--yellow">Notiz</span>` : ''}</li>`)}</ul></section>
  </div>
  <div class="pk-stack">
${also}${reach}${address && t.status !== 'done' ? roadPanel(t, address, work && !locked) : ''}
    ${work && !locked && (state.settings.ai_solve || state.settings.ai_summary) ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Hilfe der KI</h2></div><div class="pk-actions">${state.settings.ai_solve ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="solve">${icon('sparkles')} ${lastChat(t) ? 'Weiter mit der KI' : 'Lösung suchen'}</button>` : ''}${state.settings.ai_summary ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="summary">${icon('list')} Zusammenfassen</button>` : ''}</div></section>` : ''}
    ${inProject}${t.planned || t.reserved ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Aufwand</h2>${work && !locked ? html`<button type="button" class="pk-link" data-act="plan">Zeit einplanen</button>` : ''}</div>${t.planned ? html`${quotaBar({ used: t.minutes, minutes: t.planned })}<p class="pk-help">${hours(t.minutes)} von ${hours(t.planned)} gearbeitet${t.minutes > t.planned ? html`, <b>${hours(t.minutes - t.planned)} darüber</b>` : t.minutes >= t.planned * 0.8 ? html`, <b>nur noch ${hours(t.planned - t.minutes)}</b>` : ''}</p>` : ''}${t.reserved ? html`<p class="pk-help">Im Kalender eingeplant: ${hours(t.reserved)}</p>` : ''}</section>` : work && !locked && t.status !== 'done' ? closed('Aufwand', 'plan', 'Zeit einplanen') : ''}
    ${t.appointments.length || plan ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Termine</h2>${plan && !t.billed ? html`<button type="button" class="pk-link" data-act="date">Termin vereinbaren</button>` : ''}</div>${t.appointments.length ? t.appointments.map((a) => html`<div class="tk-service__head"><div><b>${c.weekday(a.day)}, ${day(a.day)}</b><small>${a.start} bis ${c.endOf(a.start, a.minutes)} Uhr, ${a.user}${a.note ? ` · ${a.note}` : ''}</small>${a.kind === 'work' ? html`<span class="pk-badge">Arbeitszeit</span>` : dateBadge(a)}</div>${mayPlan(a) && !locked ? html`<div class="pk-actions">${a.kind !== 'work' && state.settings.smtp_on ? act('tell', a.id, 'Dem Kunden mailen', 'arrow-right') : ''}${act('edit-date', a.id, 'Termin ändern', 'pencil')}${act('delete-date', a.id, 'Termin absagen', 'trash', true)}</div>` : ''}</div>`) : html`<p class="pk-muted">Noch kein Termin.</p>`}</section>` : ''}
    ${t.quota ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Kontingent des Kunden</h2></div>${quotaBar(t.quota)}<p class="pk-help">${hours(t.quota.used)} von ${hours(t.quota.minutes)} bis ${day(t.quota.to)}, ${quotaLeft(t.quota)}</p></section>` : ''}
    <section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Berechnete Zeit</h2>${t.status === 'done' ? html`<span class="pk-badge ${{ yes: 'pk-badge--green', no: '' }[t.charge] ?? 'pk-badge--yellow'}">${t.billed ? 'Übergeben' : { yes: 'Abrechenbar', no: 'Nicht abrechenbar' }[t.charge] || 'Wird geprüft'}</span>` : ''}</div>${t.bill.lines.length ? html`${billTable(t.bill)}<p class="pk-help" style="margin-top: 8px">Zusammengefasst: ${c.nameIn(c.groupings, t.bill.grouping)}</p>` : html`<p class="pk-muted">Noch nichts zu berechnen.</p>`}</section>
    ${t.links.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Verknüpft</h2></div>${t.links.map((l) => html`<div class="tk-service__head"><div><a class="pk-link" href="/tickets/${l.id}">${l.title}</a><small>${l.number} · ${c.nameIn(c.statuses, l.status)}</small></div>${work ? html`<div class="pk-actions">${act('unlink', l.id, 'Verknüpfung lösen', 'x')}</div>` : ''}</div>`)}</section>` : ''}
    ${similar.length ? html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Ähnliche Tickets</h2></div>${similar.map((x) => html`<div class="tk-similar"><a class="pk-link" href="/tickets/${x.id}">${x.title}</a><small>${x.number}${x.customer ? ` · ${x.customer}` : ''} · ${when(x.done).split(',')[0]}</small>${x.work ? html`<p>${x.work}</p>` : ''}</div>`)}</section>` : ''}
    <section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Dateien und Berichte</h2></div>
      ${t.reports.map((r) => html`<a class="pk-link" href="/reports/${r.id}">Arbeitsbericht, ${r.signer}, ${when(r.created)}</a>`)}
      ${t.files.map((f) => html`<div class="tk-service__head"><div><a class="pk-link" href="/api/files/${f.id}" target="_blank" rel="noopener">${f.name}</a><small>${fileLine(f)}</small></div>${locked || !work ? '' : act('delete-file', f.id, 'Datei löschen', 'trash', true)}</div>`)}
      <form data-files${work ? '' : html` hidden`}>${field('Fotos oder Dateien', input('files', '', { type: 'file', multiple: true }))}</form></section>
  </div></div>`;

  const position = (id) => t.positions.find((p) => String(p.id) === id), time = (id) => t.positions.flatMap((p) => p.times).find((x) => String(x.id) === id);
  const material = (id) => t.materials.find((m) => String(m.id) === id);
  const remove = (title, path, text = 'Das lässt sich nicht rückgängig machen.') => async () => { if (await window.pk95ui.confirm({ title, text, button: 'Löschen' })) { await api('DELETE', path); toast('Gelöscht.'); return true; } };
  const talkTo = async (p) => { await api('PUT', `/tickets/${t.id}`, { ...t, contact: p.name, email: p.email, phone: p.phone }); toast(`Ansprechpartner ist jetzt ${p.name || p.email || p.phone}.`); };
  const actions = {
    start: async (id) => { await api('POST', `/tickets/${t.id}/watch`, { position_id: Number(id || 0) }); await loadWatches(); return true; },
    pause: async (id) => { await api('POST', `/watches/${id}/pause`); await loadWatches(); return true; },
    stop: (id) => endWatch(watchById(Number(id)), t),
    'chat-note': (id) => { sumUpChat(Number(id)); },
    chat: (id) => openChat(t, t.events.find((e) => String(e.id) === id)), 'drop-ai': (id) => remove('Eintrag der KI löschen?', `/events/${id}`, `${t.files.some((f) => f.chat_id && String(f.event_id) === id) ? 'Auch die Anhänge aus diesem Gespräch werden gelöscht. ' : ''}Das lässt sich nicht rückgängig machen.`)(),
    solve: () => solve(t), summary: (id, b) => sumUp(t, b),
    link: () => pickTicket(t, 'Mit Ticket verknüpfen', 'Verknüpfen', (id) => api('POST', `/tickets/${t.id}/links`, { ticket: id })), unlink: async (id) => { await api('DELETE', `/tickets/${t.id}/links/${id}`); return true; },
    merge: async () => { const into = await pickTicket(t, 'Zusammenführen mit', 'Zusammenführen', (id) => api('POST', `/tickets/${t.id}/merge`, { into: id }), true); if (into) { toast('Zusammengeführt.'); go(`/tickets/${into}`); } },
    customer: () => { setTimeout(() => page.querySelector('.tk-customer .pk-combo__button').click()); },
    person: async (i) => { const p = persons[i]; await talkTo(p); return true; },
    newperson: async () => { const p = await editPerson(t.customer_id); if (p) await talkTo(p); return !!p; },
    keepperson: async () => !!await editPerson(t.customer_id, null, { name: t.contact, email: t.email, phone: t.phone }),
    accept: async () => { await api('POST', `/tickets/${t.id}/accept`); toast('Angenommen.'); return true; },
    take: () => take(t),
    snooze: () => snooze(t), wake: async () => { await api('PUT', `/tickets/${t.id}/snooze`, { until: '' }); toast('Wieder dran.'); return true; },
    leave: async () => { await api('PUT', `/tickets/${t.id}`, { ...t, assignee_id: 0 }); toast('Abgegeben.'); return true; },
    tasks: () => dialog({ title: 'Punkte hinzufügen', button: 'Hinzufügen', body: field('Punkte', area('text', '', { rows: 5, required: true, placeholder: 'Ein Punkt je Zeile' }), { required: true, wide: true }), save: async (f) => { await api('POST', `/tickets/${t.id}/tasks`, f); } }),
    'delete-task': async (id) => { await api('DELETE', `/tasks/${id}`); return true; },
    plan: () => planWork({ ticket: t }), inproject: () => chooseProject(t), outproject: async () => { await api('PUT', `/tickets/${t.id}/project`, { project: 0 }); toast('Aus dem Projekt genommen.'); return true; },
    date: () => editAppointment({ ticket: t }), 'edit-date': (id) => { const a = t.appointments.find((x) => String(x.id) === id); return a.kind === 'work' ? planWork({ a }) : editAppointment({ a }); },
    'delete-date': (id) => { const own = t.appointments.find((x) => String(x.id) === id).kind === 'work'; return remove(own ? 'Eingeplante Zeit entfernen?' : 'Termin absagen?', `/appointments/${id}`, own ? 'Das Ticket bleibt, wie es ist.' : 'Dem Kunden musst du selbst Bescheid geben.')(); },
    tell: (id) => { const a = t.appointments.find((x) => String(x.id) === id), f = page.querySelector('[data-reply-form]'); page.querySelector('[data-write] [value=reply]').click(); f.elements.text.value = appointmentText(a); f.elements.text.dispatchEvent(new Event('input', { bubbles: true })); f.elements.subject.value = `[${t.number}] Termin am ${day(a.day)}`; f.elements.appointment.value = a.id; f.elements.quote.checked = false; toast('Der Termin geht als Kalenderdatei mit.'); page.querySelector('[data-write]').scrollIntoView({ block: 'start', behavior: 'smooth' }); },
    time: (id) => recordTime({ ticket: t, position: position(id) }), 'edit-time': (id) => recordTime({ ticket: t, time: time(id) }), 'delete-time': (id) => remove('Zeit löschen?', `/times/${id}`)(),
    service: () => editPosition(t), 'edit-service': (id) => editPosition(t, position(id)), 'delete-service': (id) => remove(`${position(id).name} löschen?`, `/positions/${id}`)(),
    material: () => editMaterial(t), 'edit-material': (id) => editMaterial(t, material(id)), 'delete-material': (id) => remove(`${material(id).name} löschen?`, `/ticket-materials/${id}`)(),
    'delete-file': (id) => remove('Datei löschen?', `/files/${id}`)(), edit: async () => { await editTicket(t); },
    delete: async () => { if (await remove(`${t.number} löschen?`, `/tickets/${t.id}`, 'Es kommt mit Zeiten, Dateien und Verlauf in den Papierkorb. Dort lässt es sich 30 Tage lang zurückholen, danach ist es endgültig weg.')()) go('/tickets'); },
  };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b) return;
    b.closest('details')?.removeAttribute('open');
    try { if (await actions[b.dataset.act](b.dataset.id, b)) reload(); } catch (error) { oops(error); }
  });
  page.addEventListener('change', async (e) => {
    const s = e.target.closest('[data-solved]');
    if (s) {
      const id = Number(s.dataset.solved);
      try { await setSolved(id, s.checked); if (s.checked || t.events.find((x) => x.id === id).chat?.length > 2) sumUpChat(id); reload(); } catch (error) { s.checked = !s.checked; oops(error); }
      return;
    }
    const k = e.target.closest('[data-task]');
    if (!k) return;
    try { await api('PUT', `/tasks/${k.dataset.task}`, { done: k.checked }); reload(); } catch (error) { k.checked = !k.checked; oops(error); }
  });
  page.querySelector('.tk-customer select')?.addEventListener('change', async (e) => {
    const id = Number(e.target.value), x = customers.find((one) => one.id === id) || (await api('GET', '/customers')).find((one) => one.id === id); // it may be a new one
    if (!x || x.id === t.customer_id) return;
    // somebody of the old customer does not go along; who wrote and is known to nobody stays
    const other = !!person || !(t.contact || t.email || t.phone), who = other ? { contact: x.contact, email: x.email, phone: x.phone } : {};
    const says = [other ? x.contact && `Ansprechpartner wird ${x.contact}.` : `${t.contact || t.email} bleibt Ansprechpartner.`, 'Adresse, Abrechnungstakt und Kontingent gelten dann von dort.', t.project_id && 'Das Ticket verlässt dabei sein Projekt.'].filter(Boolean).join(' ');
    if (t.customer_id && !await window.pk95ui.confirm({ title: `Zu ${x.name} verschieben?`, text: says, button: 'Verschieben', tone: 'blue' })) { reload(); return; }
    try {
      await api('PUT', `/tickets/${t.id}`, { ...t, customer_id: x.id, ...who });
      toast(`Gehört jetzt zu ${x.name}.`);
      if (can('catalog') && !other && t.email) setTimeout(() => rememberSender(t.email, x).catch(oops));
    } catch (error) { oops(error); }
    reload();
  });
  page.addEventListener('click', (e) => { const x = e.target.closest('[data-card] > summary')?.parentElement; if (x) cards.set(Number(x.dataset.card), !x.open); });
  page.querySelector('[data-quick]').addEventListener('change', async (e) => {
    const f = { status: t.status, ...c.values(e.currentTarget) }, left = t.tasks - t.tasks_done;
    if (f.status === 'done' && t.status !== 'done' && left && !await window.pk95ui.confirm({ title: 'Trotzdem erledigt?', text: left === 1 ? 'In der Checkliste ist noch ein Punkt offen.' : `In der Checkliste sind noch ${left} Punkte offen.`, button: 'Erledigt', tone: 'blue' })) { reload(); return; }
    try { await api('PUT', `/tickets/${t.id}`, { ...t, status: f.status, priority: f.priority || t.priority, assignee_id: 'assignee_id' in f ? Number(f.assignee_id) : t.assignee_id }); toast('Gespeichert.'); } catch (error) { oops(error); }
    reload();
  });
  c.onSubmit(page.querySelector('[data-note-form]'), async (f) => { const { told } = await api('POST', `/tickets/${t.id}/notes`, f); toast(told.length ? `Gespeichert. ${told.join(' und ')} ${told.length === 1 ? 'bekommt' : 'bekommen'} Bescheid.` : 'Gespeichert.'); reload(); });
  offerNames(page.querySelector('[data-note-form] textarea'), users);
  seen(t.id).catch(() => {});
  fillRoad(page, t, address).catch(oops);
  writeReply(page, t, snippets, customer);
  page.querySelector('[data-files]').addEventListener('change', async (e) => {
    const body = new FormData();
    for (const f of e.target.files || []) body.append('file', f);
    if (![...body].length) return;
    try { await api('POST', `/tickets/${t.id}/files`, body); toast('Hochgeladen.'); reload(); } catch (error) { oops(error); }
  });
}
/** What the customer says to an appointment. */
export const dateBadge = (a) => a.answer === 'yes' ? html`<span class="pk-badge pk-badge--green">Zugesagt</span>` : a.answer === 'other' ? html`<span class="pk-badge pk-badge--yellow">Wünscht anderen Termin</span>` : a.told ? html`<span class="pk-badge">Verschickt</span>` : '';

/** Asks for another ticket and does something with it. Resolves to its id. */
async function pickTicket(t, title, button, run, merge) {
  const list = (await api('GET', `/tickets?state=${merge ? 'open' : 'all'}&asleep=1`)).filter((x) => x.id !== t.id && !x.merged_into && (!merge || !t.customer_id || !x.customer_id || x.customer_id === t.customer_id));
  if (!list.length) throw new c.Problem(merge ? 'Es gibt kein passendes offenes Ticket dieses Kunden.' : 'Es gibt kein anderes Ticket.');
  let chosen = 0;
  const ok = await dialog({
    title, button, body: html`${field('Ticket', select('ticket', [['', 'Bitte wählen'], ...list.map((x) => [x.id, `${x.number} ${x.title}`, x.customer])], '', { required: true, 'data-pk-search': 'ja' }), { required: true, wide: true })}
      ${merge ? html`<div class="pk-note pk-note--yellow pk-form__wide"><div><b>Das lässt sich nicht rückgängig machen</b>Verlauf, Zeiten, Material, Dateien und Termine von ${t.number} wandern in das gewählte Ticket. ${t.number} bleibt leer zurück und verweist darauf.</div></div>` : ''}`,
    save: async (f) => { chosen = Number(f.ticket); await run(chosen); },
  });
  return ok ? chosen : 0;
}

/** Lets a ticket rest until a day. */
function snooze(t) {
  const at = (days) => { const d = new Date(); d.setDate(d.getDate() + days); return c.isoDay(d); }, monday = (8 - new Date().getDay()) % 7 || 7;
  const quick = [['Morgen', at(1)], ['In 3 Tagen', at(3)], ['Nächsten Montag', at(monday)], ['In 2 Wochen', at(14)], ['In einem Monat', at(30)]];
  return dialog({
    title: `${t.number} ruhen lassen`, button: 'Ruhen lassen',
    body: html`<p class="pk-form__wide">Bis dahin steht das Ticket nicht mehr in den offenen Listen. An dem Tag ist es ab 7 Uhr von selbst wieder dran.</p><div class="pk-actions pk-form__wide">${quick.map(([name, date]) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-until="${date}">${name}</button>`)}</div>
      ${field('Wieder dran am', input('until', t.snooze && t.snooze !== 'after' ? t.snooze : at(monday), { type: 'date', required: true, min: at(1) }), { required: true, wide: true })}${field('Warum?', input('note', t.snooze === 'after' ? '' : t.snooze_note, { maxlength: 300, placeholder: 'Zum Beispiel: Ware kommt in KW 2' }), { wide: true })}`,
    ready: (el) => el.addEventListener('click', (e) => { const b = e.target.closest('[data-until]'); if (!b) return; const f = el.querySelector('form').elements.until; f.value = b.dataset.until; f.dispatchEvent(new Event('change', { bubbles: true })); }),
    save: async (f) => { await api('PUT', `/tickets/${t.id}/snooze`, f); toast(`Ruht bis ${day(f.until)}.`); },
  });
}

/** What came or went with a mail: pictures as such, everything else by name. */
export const attachments = (t, e) => shown(t.files.filter((f) => f.event_id === e.id && !f.chat_id)); // those stand at their message
export const shown = (all) => {
  const seen = all.filter((f) => /^image\/(png|jpeg|gif|webp)$/.test(f.mime)), rest = all.filter((f) => !seen.includes(f));
  return html`${seen.length ? html`<div class="tk-pictures">${seen.map((f) => html`<a href="/api/files/${f.id}" target="_blank" rel="noopener"><img src="/api/files/${f.id}" alt="${f.name}" loading="lazy"></a>`)}</div>` : ''}${rest.length ? html`<div class="pk-actions tk-files">${rest.map((f) => html`<a class="pk-link" href="/api/files/${f.id}" target="_blank" rel="noopener">${f.name}</a><small>${c.fileSize(f.size)}</small>`)}</div>` : ''}`;
};
const fileLine = (f) => `${c.fileSize(f.size)}, ${when(f.created)}${f.chat_id ? ', aus dem Gespräch mit der KI' : ''}`;

/** Says when a customer has the same trouble again and again; twice may be chance. */
const repeated = ({ days, tickets: list }) => {
  const n = list.length + 1;
  return n < 3 ? '' : html`<details class="pk-panel tk-again"><summary>${icon('sync')}<span><b>${{ 3: 'Drittes', 4: 'Viertes', 5: 'Fünftes' }[n] || `${n}.`} Mal in ${days} Tagen</b><small>Vielleicht lohnt sich eine dauerhafte Lösung</small></span>${icon('chevron-down')}</summary><ul>${list.slice(0, 8).map((x) => html`<li><a class="pk-link" href="/tickets/${x.id}">${x.title}</a><small>${x.number} · ${when(x.created).split(',')[0]} · ${c.nameIn(c.statuses, x.status)}</small></li>`)}</ul></details>`;
};

/**
 * A mail in the history. What was written before, and comes along with every answer, is there to open.
 * Whoever answers between the lines of the old text is shown as a whole: nothing new may hide.
 */
const before = /^(?:>|Am [^\n]{0,60}(?:\d{4}|\d:\d\d)[^\n]{0,200} schrieb\b|On [^\n]{0,60}(?:\d{4}|\d:\d\d)[^\n]{0,200} wrote:|-{2,} ?(?:Urspr.ngliche Nachricht|Original Message) ?-{2,}|(?:Von|From): [^\n]+\n(?:Gesendet|Datum|Sent|Date): )/m;
export function splitMail(text) {
  const at = text.search(before), rest = at > 0 ? text.slice(at) : '';
  if (!text.slice(0, Math.max(at, 0)).trim() || /^>[^\n]*\n(?:[^\n]*\n)*?(?!>)[^\n]*\S/m.test(rest)) return [text, ''];
  return [text.slice(0, at).trim(), rest.trim()];
}
const written = (text) => {
  const [now, old] = splitMail(text);
  return html`<p class="tk-text">${now}</p>${old ? html`<details class="pk-more tk-before"><summary>${icon('chevron-down')}Früherer Schriftwechsel</summary><div class="tk-text">${old}</div></details>` : ''}`;
};

/** Whether the AI wrote an entry of the history: an answer to us, or why it has no question. */
const byAI = (e) => e.kind === 'ai' || (e.kind === 'event' && e.author === 'KI');

/** The address in "Name <address>". */
const sender = (author) => author.match(/<([^<>]+)>$/)?.[1] || author;

/** The form for an answer: written by hand, drafted by the AI, or its question to send. Only a click sends it. */
function writeReply(page, t, snippets, customer) {
  const form = page.querySelector('[data-reply-form]'), note = page.querySelector('[data-note-form]'), text = form.elements?.text;
  const show = (reply) => {
    form.hidden = !reply;
    note.hidden = reply;
    page.querySelectorAll('[data-write] button').forEach((b) => b.setAttribute('aria-pressed', String((b.value === 'reply') === reply)));
    (reply ? text : note.elements.text)?.focus();
  };
  page.querySelector('[data-write]').addEventListener('click', (e) => { if (e.target.matches('button')) show(e.target.value === 'reply'); });
  page.addEventListener('click', (e) => {
    const id = e.target.closest('[data-answer]')?.dataset.answer, mail = id && t.events.find((x) => String(x.id) === id);
    if (!mail) return;
    show(true);
    if (text) { form.elements.to.value = sender(mail.author); quote(mail, true); }
    page.querySelector('[data-write]').scrollIntoView({ block: 'start', behavior: 'smooth' });
  });
  if (!text) return; // sending is not set up

  // copies: typed, or picked from the persons of the customer
  const cc = form.elements.cc, menu = form.querySelector('[data-cc]'), low = (v) => v.trim().toLowerCase();
  const copies = () => cc.value.split(/[,;]/).map((v) => v.trim()).filter(Boolean), addressIn = (v) => low(sender(v));
  const mark = () => menu?.querySelectorAll('[data-copy]').forEach((b) => {
    b.hidden = low(b.dataset.copy) === low(form.elements.to.value);
    b.setAttribute('aria-pressed', String(copies().some((v) => addressIn(v) === low(b.dataset.copy))));
  });
  menu?.addEventListener('toggle', mark);
  menu?.addEventListener('click', (e) => {
    const who = e.target.closest('[data-copy]')?.dataset.copy;
    if (!who) return;
    e.stopPropagation(); // stays open for the next one
    const now = copies(), rest = now.filter((v) => addressIn(v) !== low(who));
    cc.value = (rest.length < now.length ? rest : [...now, who]).join(', ');
    cc.dispatchEvent(new Event('input', { bubbles: true }));
    mark();
  });
  // who read along with the customer's mail does so with the answer; what somebody typed here stays
  const hint = form.querySelector('[data-taken]');
  let taken = [];
  cc.addEventListener('input', () => { hint.hidden = !copies().some((v) => taken.map(low).includes(addressIn(v))); });
  const take = (list, from, again) => {
    if (!again && list.join() === taken.join()) return;
    const old = taken.map(low), added = list.map(low);
    cc.value = [...list, ...copies().filter((v) => !old.includes(addressIn(v)) && !added.includes(addressIn(v)))].join(', ');
    taken = list;
    hint.textContent = `Übernommen aus der E-Mail von ${from}.`;
    hint.hidden = !list.length;
    mark();
  };

  // what the customer wrote goes back below the answer, but by itself only to whom it came from
  const box = form.querySelector('[data-quote]'), same = (mail) => sender(mail.author).toLowerCase() === form.elements.to.value.trim().toLowerCase();
  const letters = t.events.filter((x) => x.kind === 'mail' || x.kind === 'portal'); // newest first
  let shownMail = null, answers = '';
  async function quote(mail, clicked) {
    shownMail = mail;
    answers = '';
    box.hidden = true;
    if (!mail) return;
    let q;
    try { q = await api('GET', `/tickets/${t.id}/quote/${mail.id}`); } catch (error) { oops(error); return; }
    if (shownMail !== mail) return; // another one by now
    if (clicked && q.subject) {
      const plain = q.subject.replace(/^((re|aw|antwort)\s*:\s*)+/i, '');
      form.elements.subject.value = `Re: ${plain}${plain.includes(t.number) ? '' : ` [${t.number}]`}`;
    }
    take(same(mail) ? q.cc : [], q.from.replace(/ <.*/, ''), clicked);
    if (!q.text) return; // only a picture
    answers = mail.id;
    form.elements.quote.checked = same(mail);
    box.querySelector('.pk-check span').firstChild.textContent = `Nachricht von ${q.from.replace(/ <.*/, '')} mitschicken`;
    const at = new Date(q.at * 1000).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' });
    box.querySelector('small').textContent = same(mail) ? `Vom ${at}. Sie steht unter deinem Text, wie bei jeder Antwort.` : `Vom ${at}. Die E-Mail geht an jemand anderen, deshalb bleibt sie weg, bis du sie anhakst.`;
    box.querySelector('.tk-text').textContent = q.text;
    box.hidden = false;
  }
  const pick = () => { const next = letters.find(same) || shownMail; if (next !== shownMail || next) quote(next); };
  form.elements.to.addEventListener('change', pick);
  pick();
  form.querySelector('[data-drop]')?.addEventListener('click', async () => { try { await api('DELETE', `/tickets/${t.id}/suggestion`); reload(); } catch (error) { oops(error); } });
  const put = (value) => { text.value = value; text.dispatchEvent(new Event('input', { bubbles: true })); };
  form.elements.snippet?.addEventListener('change', (e) => {
    const x = snippets.find((one) => String(one.id) === e.target.value);
    if (!x) return;
    const known = { kontakt: t.contact || customer?.contact, kunde: t.customer, ticket: t.number, titel: t.title, techniker: state.user.name, firma: state.settings.company };
    const filled = x.text.replace(/\{(\p{L}+)\}/gu, (all, name) => name.toLowerCase() in known ? known[name.toLowerCase()] || `[${name}]` : all), at = text.selectionStart ?? text.value.length;
    put(text.value.slice(0, at) + filled + text.value.slice(text.selectionEnd ?? at));
    text.focus();
    e.target.value = '';
    e.target.dispatchEvent(new Event('change', { bubbles: true }));
  });
  const draft = form.querySelector('[data-draft]'), undo = form.querySelector('[data-undo]');
  let mine = '';
  draft?.addEventListener('click', async () => {
    const before = text.value;
    draft.disabled = text.readOnly = true;
    draft.lastChild.textContent = ' KI schreibt …';
    form.querySelector('[data-note]')?.remove();
    try {
      const r = await api('POST', `/tickets/${t.id}/reply-draft`, { notes: before });
      mine = before;
      put(r.text);
      undo.hidden = !mine.trim();
      text.focus();
    } catch (error) { c.showProblem(form, error); } finally { draft.disabled = text.readOnly = false; draft.lastChild.textContent = ' KI-Entwurf'; }
  });
  undo?.addEventListener('click', () => { put(mine); undo.hidden = true; });
  c.onSubmit(form, async (f) => {
    const gap = f.text.match(/\[[^\]\n]{1,60}\]/);
    if (gap && !await window.pk95ui.confirm({ title: 'Platzhalter stehen lassen?', text: `Im Text steht noch „${gap[0]}“.`, button: 'Trotzdem senden', tone: 'blue' })) return;
    const body = new FormData();
    for (const k of ['to', 'cc', 'subject', 'text', 'appointment']) body.append(k, f[k]);
    if (f.wait) body.append('wait', '1');
    if (f.quote && answers) body.append('quote', answers);
    for (const file of form.querySelector('[name=files]').files) body.append('files', file);
    await api('POST', `/tickets/${t.id}/reply`, body);
    toast('E-Mail verschickt.');
    reload();
  });
}
