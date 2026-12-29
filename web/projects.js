// Projects: a larger job with its tickets, for example a new server.
import * as c from './core.js';
import { go, reload, ticketBadges } from './tickets.js';
import { quotaBar } from './contracts.js';
const { html, icon, api, state, can, field, input, area, select, check, dialog, toast, oops, hours, day } = c;

export const projectBar = (p) => p.tickets ? html`<div class="pk-usage"><div class="pk-bar ${p.tickets_done === p.tickets ? 'pk-bar--green' : ''}"><span style="--pk-value: ${(p.tickets_done / p.tickets * 100).toFixed(1)}%"></span></div><span class="tk-nowrap">${p.tickets_done} von ${p.tickets}</span></div>` : html`<span class="pk-muted">Noch keine Tickets</span>`;
const late = (p) => p.due && !p.done && p.due < c.isoDay(new Date());
const people = (users, value) => [['0', 'Niemand'], ...users.filter((u) => u.active || u.id === value).map((u) => [u.id, u.name])];

/** The form of a project. from: another one it is made like. */
export async function editProject(p, { from, customer } = {}) {
  const [customers, users] = await Promise.all([api('GET', '/customers'), api('GET', '/users')]), v = p || { ...(from ? { title: from.title, description: from.description } : {}), customer_id: customer || 0, lead_id: state.user.id };
  return dialog({
    title: p ? `${p.number} bearbeiten` : from ? `Projekt wie „${from.title}“` : 'Neues Projekt', wide: true, button: p ? 'Speichern' : 'Anlegen',
    body: html`${from ? html`<p class="pk-form__wide">Alle ${from.tickets} Tickets kommen mit: Titel, Beschreibung, Checkliste, Leistungen, geplanter Aufwand und Reihenfolge. Verlauf, Zeiten und Termine nicht.</p>` : ''}
      ${field('Name', input('title', v.title, { required: true, maxlength: 200, placeholder: 'Zum Beispiel: Neuer Server' }), { required: true, wide: true })}
      ${field('Kunde', select('customer_id', [['0', 'Intern, ohne Kunde'], ...customers.filter((x) => !x.archived || x.id === v.customer_id).map((x) => [x.id, x.name, x.number])], v.customer_id, { 'data-pk-search': 'ja' }))}
      ${field('Leitung', select('lead_id', people(users, v.lead_id), v.lead_id))}${field('Fertig bis', input('due', v.due, { type: 'date' }))}
      ${field('Beschreibung', area('description', v.description, { rows: 3 }), { wide: true })}
      ${p || from ? '' : field('Tickets', area('titles', '', { rows: 5, placeholder: 'Server einrichten\nDatenübernahme\nArbeitsplätze umstellen' }), { wide: true, help: 'Je Zeile ein Ticket. Du kannst sie auch später hinzufügen.' })}${p || from ? '' : inTurn}`,
    ready: (el) => el.querySelector('[name=title]').focus(),
    save: async (f) => {
      const body = { title: f.title, description: f.description, due: f.due, customer_id: Number(f.customer_id), lead_id: Number(f.lead_id) };
      if (p) { await api('PUT', `/projects/${p.id}`, body); toast('Gespeichert.'); return; }
      const { id } = await api('POST', from ? `/projects/${from.id}/copy` : '/projects', body);
      if (f.titles) { const { ids } = await api('POST', `/projects/${id}/tickets`, { titles: f.titles }); if (f.turn) await api('PUT', `/projects/${id}/sequence`, { ids }); }
      toast('Projekt angelegt.');
      go(`/projects/${id}`);
    },
  });
}

const states = [['open', 'Laufend'], ['done', 'Abgeschlossen'], ['all', 'Alle']];

export async function projects(page, { query }) {
  const f = { state: query.get('state') || 'open', q: query.get('q') || '' };
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Projekte</h1><p>Größere Aufträge aus mehreren Tickets</p></div><div class="pk-actions">${can('plan') ? html`<button type="button" class="pk-btn" data-new>${icon('plus')} Neues Projekt</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><form class="pk-filters" role="search"><label class="pk-search">${icon('search')}<span class="pk-sr">Projekte suchen</span><input class="pk-input" name="q" type="search" placeholder="Name, Kunde" value="${f.q}"></label><select class="pk-input" name="state" aria-label="Stand">${c.options(states, f.state)}</select></form></div><div data-list></div></section>`;
  const form = page.querySelector('form'), list = page.querySelector('[data-list]');
  let run = 0;
  const draw = async () => {
    const mine = ++run, params = new URLSearchParams(Object.entries(c.values(form)).filter(([k, v]) => v && !(k === 'state' && v === 'open'))), found = await api('GET', '/projects?' + params);
    if (mine !== run) return;
    if (page.isConnected) history.replaceState(null, '', '/projects' + (String(params) ? '?' + params : ''));
    list.innerHTML = found.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Projekt</th><th>Erledigt</th><th>Leitung</th><th>Fertig bis</th><th class="pk-table__num">Zeit</th></tr></thead><tbody>
      ${found.map((p) => html`<tr><td><a href="/projects/${p.id}">${p.title}</a><small>${p.number} · ${p.customer || 'intern'}${p.next ? ` · nächster Termin ${day(p.next).slice(0, 6)}` : ''}</small></td><td data-label="Erledigt">${projectBar(p)}</td><td data-label="Leitung">${p.lead || html`<span class="pk-muted">Niemand</span>`}</td>
        <td data-label="Fertig bis">${p.done ? html`<span class="pk-badge pk-badge--green">Abgeschlossen</span>` : p.due ? html`<span class="${late(p) ? 'pk-badge pk-badge--red' : ''}">${day(p.due)}</span>` : html`<span class="pk-muted">–</span>`}</td><td data-label="Zeit" class="pk-table__num">${hours(p.worked)}${p.planned ? html`<small>von ${hours(p.planned)}</small>` : ''}</td></tr>`)}</tbody></table></div>`
      : c.empty('rocket', 'Keine Projekte', f.q ? 'Ändere die Suche.' : 'Lege eins an, wenn ein Auftrag aus mehreren Tickets besteht, zum Beispiel ein neuer Server.');
  };
  form.addEventListener('submit', (e) => e.preventDefault());
  form.addEventListener('input', c.later(() => draw().catch(oops)));
  page.querySelector('[data-new]')?.addEventListener('click', () => editProject().catch(oops));
  await draw();
}

async function addTickets(p) {
  const [users, services] = await Promise.all([api('GET', '/users'), api('GET', '/services')]), plan = can('plan');
  return dialog({
    title: 'Tickets hinzufügen', button: 'Hinzufügen',
    body: html`${field('Tickets', area('titles', '', { rows: 5, required: true, placeholder: 'Server einrichten\nDatenübernahme' }), { required: true, wide: true, help: `Je Zeile ein Ticket${p.customer ? ` für ${p.customer}` : ''}.` })}
      ${field('Zuständig', select('assignee_id', plan ? people(users) : [['0', 'Niemand'], [state.user.id, state.user.name]], 0))}${field('Geplanter Aufwand', input('planned', '', { inputmode: 'decimal', placeholder: 'Stunden je Ticket' }))}
      ${field('Leistung', select('service_id', [['0', 'Keine'], ...services.filter((s) => s.unit === 'hour' && !s.archived).map((s) => [s.id, s.name])], 0), { wide: true, help: 'Steht dann schon in jedem Ticket, ihr tragt nur noch die Zeit ein.' })}${plan ? inTurn : ''}`,
    ready: (el) => el.querySelector('textarea').focus(),
    save: async (f) => { const { ids } = await api('POST', `/projects/${p.id}/tickets`, { titles: f.titles, assignee_id: Number(f.assignee_id), service_id: Number(f.service_id), planned: c.minutesOf(f.planned, 'planned') }); if (f.turn) await api('PUT', `/projects/${p.id}/sequence`, { ids }); toast(ids.length === 1 ? 'Ein Ticket hinzugefügt.' : `${ids.length} Tickets hinzugefügt.`); },
  });
}

/** Which tickets come before one. Those that wait for it themselves are not offered. */
function chooseBefore(t, tickets, after) {
  const later = new Set([t.id]);
  for (let size = 0; size !== later.size;) { size = later.size; for (const [id, before] of Object.entries(after)) if (before.some((x) => later.has(x))) later.add(Number(id)); }
  const list = tickets.filter((x) => !later.has(x.id)), now = after[t.id] || [];
  if (!list.length) throw new c.Problem('Alle anderen Tickets warten schon auf dieses.');
  return dialog({
    title: `Was kommt vor „${t.title}“?`, button: 'Speichern',
    body: html`<fieldset class="pk-group pk-form__wide"><legend>Erst wenn das erledigt ist, ist dieses Ticket dran</legend><div class="pk-stack">${list.map((x) => html`<label class="pk-check"><input type="checkbox" name="before:${x.id}"${now.includes(x.id) ? html` checked` : ''}><span>${x.title}${x.status === 'done' ? html`<small>Erledigt</small>` : ''}</span></label>`)}</div></fieldset><p class="pk-help pk-form__wide">Bis dahin ruht es und steht in keiner offenen Liste.</p>`,
    save: async (f) => { await api('PUT', `/tickets/${t.id}/after`, { after: list.filter((x) => f[`before:${x.id}`]).map((x) => x.id) }); toast('Gespeichert.'); },
  });
}
const inTurn = check('turn', 'Nacheinander abarbeiten', false, 'Jedes Ticket ruht, bis das davor erledigt ist, und ist dann von selbst dran.');

async function takeTicket(p) {
  const list = (await api('GET', `/tickets?state=all${p.customer_id ? `&customer=${p.customer_id}` : ''}`)).filter((t) => t.project_id !== p.id && !t.merged_into && !t.billed && (!t.customer_id || t.customer_id === p.customer_id));
  if (!list.length) throw new c.Problem('Es gibt kein passendes Ticket dieses Kunden.');
  return dialog({
    title: 'Vorhandenes Ticket aufnehmen', button: 'Aufnehmen',
    body: field('Ticket', select('ticket', [['', 'Bitte wählen'], ...list.map((t) => [t.id, `${t.number} ${t.title}`, t.project || c.nameIn(c.statuses, t.status)])], '', { required: true, 'data-pk-search': 'ja' }), { required: true, wide: true }),
    save: async (f) => { await api('PUT', `/tickets/${f.ticket}/project`, { project: p.id }); toast('Aufgenommen.'); },
  });
}

/** Asks for a project of the ticket's customer and puts the ticket into it. */
export async function chooseProject(t) {
  const list = (await api('GET', '/projects')).filter((p) => p.id !== t.project_id && (!t.customer_id || p.customer_id === t.customer_id));
  if (!list.length) throw new c.Problem(t.customer_id ? 'Für diesen Kunden gibt es kein laufendes Projekt.' : 'Es gibt kein laufendes Projekt.');
  return dialog({
    title: `${t.number} in ein Projekt aufnehmen`, button: 'Aufnehmen',
    body: field('Projekt', select('project', list.map((p) => [p.id, p.title, p.customer || 'intern']), list[0].id, { 'data-pk-search': 'ja' }), { wide: true }),
    save: async (f) => { await api('PUT', `/tickets/${t.id}/project`, { project: Number(f.project) }); toast('Aufgenommen.'); },
  });
}

/** The part of a ticket about its project. */
export async function projectPanel(t) {
  if (!t.project_id) return '';
  const { project: p, tickets } = await api('GET', `/projects/${t.project_id}`), next = tickets.filter((x) => x.id !== t.id && x.status !== 'done');
  return html`<section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Projekt</h2></div><div><a class="pk-link" href="/projects/${p.id}">${p.title}</a>${projectBar(p)}</div>
    ${next.length ? html`<div><span class="pk-label">Noch offen</span>${next.slice(0, 5).map((x) => html`<div class="tk-similar"><a class="pk-link" href="/tickets/${x.id}">${x.title}</a><small>${x.snooze === 'after' ? 'Noch nicht dran' : c.nameIn(c.statuses, x.status)} · ${x.assignee || 'niemand zuständig'}</small></div>`)}${next.length > 5 ? html`<small class="pk-muted">und ${next.length - 5} weitere</small>` : ''}</div>` : ''}</section>`;
}

export async function project(page, { params, title }) {
  const { project: p, tickets, appointments, after } = await api('GET', `/projects/${params[0]}`), plan = can('plan'), work = can('work', 'plan'), open = tickets.filter((t) => t.status !== 'done');
  title(`${p.number} ${p.title}`);
  const before = (t) => (after[t.id] || []).map((id) => tickets.find((x) => x.id === id)).filter((x) => x && x.status !== 'done'), arrange = plan && !p.done && open.length > 1;
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/projects">${icon('back')} Projekte</a><h1>${p.title} ${p.done ? html`<span class="pk-badge pk-badge--green">Abgeschlossen</span>` : late(p) ? html`<span class="pk-badge pk-badge--red">Überfällig</span>` : ''}</h1><p>${p.number} · ${p.customer ? html`<a class="pk-link" href="/customers/${p.customer_id}">${p.customer}</a>` : 'intern'}</p></div>
      <div class="pk-actions">${work && !p.done ? html`<button type="button" class="pk-btn" data-act="add">${icon('plus')} Tickets hinzufügen</button>` : ''}${plan ? html`<button type="button" class="pk-btn pk-btn--plain" data-act="${p.done ? 'open' : 'done'}">${icon(p.done ? 'refresh' : 'check')} ${p.done ? 'Wieder öffnen' : 'Abschließen'}</button>` : ''}
        ${work ? html`<details class="pk-menu"><summary class="pk-btn pk-btn--plain">Mehr ${icon('chevron-down')}</summary><div class="pk-menu__box"><button type="button" data-act="take">${icon('link')} Vorhandenes Ticket aufnehmen</button>${plan ? html`<button type="button" data-act="edit">${icon('pencil')} Bearbeiten</button><button type="button" data-act="copy">${icon('copy')} Als neues Projekt kopieren</button><hr><button type="button" class="red" data-act="delete">${icon('trash')} Löschen</button>` : ''}</div></details>` : ''}</div></div>
    ${tickets.length && !open.length && !p.done && plan ? html`<div class="pk-note pk-note--green"><div><b>Alle Tickets sind erledigt</b>Du kannst das Projekt abschließen.</div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="done">Abschließen</button></div>` : ''}
    <div class="tk-ticket"><div class="pk-stack">
      ${p.description ? html`<section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Beschreibung</h2></div><p class="tk-text">${p.description}</p></section>` : ''}
      <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Tickets</h2>${arrange ? html`<details class="pk-menu"><summary class="pk-btn pk-btn--plain pk-btn--small">Reihenfolge ${icon('chevron-down')}</summary><div class="pk-menu__box"><button type="button" data-act="turn">${icon('list')} Alle nacheinander</button>${Object.keys(after).length ? html`<button type="button" data-act="noturn">${icon('x')} Keine Reihenfolge</button>` : ''}</div></details>` : ''}</div>${tickets.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Ticket</th><th>Status</th><th>Zuständig</th><th class="pk-table__num">Zeit</th><th><span class="pk-sr">Reihenfolge</span></th></tr></thead><tbody>
        ${tickets.map((t, i) => html`<tr class="${t.status === 'done' ? 'pk-table__off' : ''}"><td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number}${t.tasks ? ` · Checkliste ${t.tasks_done} von ${t.tasks}` : ''}</small>${t.status !== 'done' && before(t).length ? html`<small>${icon('arrow-right')} nach ${before(t).map((x) => `„${x.title}“`).join(' und ')}</small>` : ''}</td><td data-label="Status"><span class="pk-actions">${c.statusBadge(t)}${ticketBadges(t)}</span></td><td data-label="Zuständig">${t.assignee || html`<span class="pk-muted">Niemand</span>`}</td>
          <td data-label="Zeit" class="pk-table__num">${t.minutes || t.planned ? hours(t.minutes) : '–'}${t.planned ? html`<small>von ${hours(t.planned)}</small>` : ''}</td><td class="pk-table__act">${arrange && t.status !== 'done' ? html`<button type="button" class="pk-iconbtn" data-act="before" data-id="${t.id}" aria-label="Was kommt vor ${t.title}?" data-pk-tip="Was kommt davor?">${icon('link')}</button>` : ''}${plan ? html`${i ? html`<button type="button" class="pk-iconbtn" data-act="up" data-id="${t.id}" aria-label="${t.title} nach oben">${icon('chevron-up')}</button>` : ''}${i < tickets.length - 1 ? html`<button type="button" class="pk-iconbtn" data-act="down" data-id="${t.id}" aria-label="${t.title} nach unten">${icon('chevron-down')}</button>` : ''}` : ''}</td></tr>`)}</tbody></table></div>` : html`<p class="pk-pad pk-muted">Noch keine Tickets.</p>`}</section>
    </div><div class="pk-stack">
      <section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Stand</h2></div><div><span class="pk-label">Tickets erledigt</span>${projectBar(p)}</div>${p.planned ? html`<div><span class="pk-label">Aufwand verbraucht</span>${quotaBar({ used: p.worked, minutes: p.planned })}</div>` : ''}<dl class="pk-kv"><div><dt>Leitung</dt><dd>${p.lead || 'Niemand'}</dd></div>${p.due ? html`<div><dt>Fertig bis</dt><dd>${day(p.due)}</dd></div>` : ''}<div><dt>Gearbeitet</dt><dd>${hours(p.worked)}</dd></div>${p.planned ? html`<div><dt>Geplant</dt><dd>${hours(p.planned)}</dd></div>` : ''}<div><dt>Angelegt</dt><dd>${c.when(p.created)}</dd></div></dl></section>
      ${appointments.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Nächste Termine</h2></div><ul class="pk-list">${appointments.map((a) => html`<li><time>${c.weekday(a.day).slice(0, 2)}, ${day(a.day).slice(0, 6)}<br>${a.start}–${c.endOf(a.start, a.minutes)}</time><div><a class="pk-link" href="/tickets/${a.ticket_id}">${a.title}</a><small>${a.user}${a.kind === 'work' ? ', Arbeitszeit' : ', beim Kunden'}</small></div></li>`)}</ul></section>` : ''}
    </div></div>`;
  const move = async (id, by) => { const ids = tickets.map((t) => t.id), i = ids.indexOf(Number(id)); ids.splice(i + by, 0, ...ids.splice(i, 1)); await api('PUT', `/projects/${p.id}/order`, { ids }); return true; };
  const end = async (done) => { await api('PUT', `/projects/${p.id}/done`, { done }); toast(done ? 'Abgeschlossen.' : 'Wieder offen.'); return true; };
  const turn = async (off) => { await api('PUT', `/projects/${p.id}/sequence`, { ids: open.map((t) => t.id), off }); toast(off ? 'Alle Tickets sind wieder dran.' : 'Jedes Ticket wartet jetzt auf das davor.'); return true; };
  const actions = {
    before: (id) => chooseBefore(tickets.find((t) => String(t.id) === id), tickets, after), noturn: () => turn(true),
    turn: async () => await window.pk95ui.confirm({ title: 'Alle nacheinander?', text: `Zuerst ist „${open[0].title}“ dran. Jedes weitere Ticket ruht, bis das darüber erledigt ist. Es gilt die Reihenfolge der Liste.`, button: 'Nacheinander', tone: 'blue' }) && turn(false),
    add: () => addTickets(p), take: () => takeTicket(p), edit: () => editProject(p), copy: () => editProject(null, { from: p, customer: p.customer_id }), up: (id) => move(id, -1), down: (id) => move(id, 1), open: () => end(false),
    done: async () => { if (open.length && !await window.pk95ui.confirm({ title: 'Trotzdem abschließen?', text: open.length === 1 ? 'Ein Ticket ist noch offen. Es bleibt, wie es ist.' : `${open.length} Tickets sind noch offen. Sie bleiben, wie sie sind.`, button: 'Abschließen', tone: 'blue' })) return false; return end(true); },
    delete: async () => { if (!await window.pk95ui.confirm({ title: `${p.title} löschen?`, text: 'Die Tickets bleiben erhalten, sie gehören danach zu keinem Projekt mehr.', button: 'Löschen' })) return false; await api('DELETE', `/projects/${p.id}`); toast('Gelöscht.'); go('/projects'); return false; },
  };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b) return;
    b.closest('details')?.removeAttribute('open');
    try { if (await actions[b.dataset.act](b.dataset.id)) reload(); } catch (error) { oops(error); }
  });
}
