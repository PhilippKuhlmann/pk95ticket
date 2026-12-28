// Dispatch: checking what comes in, assigning people, appointments with customers.
import * as c from './core.js';
import { go, reload, ticketTable, attachments, dateBadge } from './tickets.js';
const { html, icon, api, state, can, field, input, area, select, check, dialog, toast, oops, day } = c;

const people = (users, value) => users.filter((u) => u.active || u.id === value).map((u) => [u.id, u.name, u.role_names.join(', ')]);

/** The form of an appointment. Asks before somebody is sent to two places at once. */
export async function editAppointment({ ticket, a, date }) {
  const [users, open] = await Promise.all([api('GET', '/users'), ticket || a ? [] : api('GET', '/tickets')]);
  const v = a || { user_id: ticket?.assignee_id || '', day: date || '', start: '', note: '' };
  return dialog({
    title: a ? 'Termin ändern' : 'Termin vereinbaren', button: a ? 'Speichern' : 'Eintragen',
    body: html`${ticket || a ? '' : field('Ticket', select('ticket', [['', 'Bitte wählen'], ...open.map((t) => [t.id, `${t.number} ${t.title}`, t.customer])], '', { required: true, 'data-pk-search': 'ja' }), { required: true, wide: true })}
      ${field('Wer fährt hin?', select('user_id', [['', 'Bitte wählen'], ...people(users, v.user_id)], v.user_id, { required: true }), { required: true, wide: true })}
      <div class="pk-form__wide tk-when">${field('Datum', input('day', v.day, { type: 'date', required: true }), { required: true })}${field('Von', input('start', v.start, { type: 'time', required: true }), { required: true })}${field('Bis', input('end', a ? c.endOf(a.start, a.minutes) : '', { type: 'time', required: true }), { required: true })}</div>
      ${field('Notiz', input('note', v.note, { maxlength: 1000, placeholder: 'Zum Beispiel: Schlüssel beim Hausmeister' }), { wide: true })}`,
    save: async (f) => {
      const send = (force) => api(a ? 'PUT' : 'POST', a ? `/appointments/${a.id}` : `/tickets/${ticket?.id || f.ticket}/appointments`, { ...f, user_id: Number(f.user_id), force });
      try { await send(false); } catch (error) {
        if (!error.fields?.overlap) throw error;
        if (!await window.pk95ui.confirm({ title: 'Termin überschneidet sich', text: `${error.message}. Trotzdem eintragen?`, button: 'Trotzdem eintragen', tone: 'blue' })) throw new c.Problem('Wähle eine andere Zeit oder Person.');
        await send(true);
      }
      toast(a ? 'Gespeichert.' : 'Termin eingetragen.');
    },
  });
}

/** Everything the dispatcher decides about a ticket that came in, in one form. */
async function checkIncoming(id) {
  const [t, users, customers] = await Promise.all([api('GET', `/tickets/${id}`), api('GET', '/users'), api('GET', '/customers')]);
  const mail = t.events.find((e) => e.kind === 'mail');
  return dialog({
    title: `${t.number} prüfen`, wide: true, button: 'Annehmen',
    body: html`${field('Titel', input('title', t.title, { required: true, maxlength: 200 }), { required: true, wide: true })}
      ${field('Beschreibung', area('description', t.description, { rows: 4 }), { wide: true })}
      ${mail ? html`<details class="pk-more pk-form__wide"><summary>${icon('chevron-down')}Original der E-Mail</summary><div class="tk-text">${mail.author}\n\n${mail.text}</div></details>${attachments(t, mail)}` : ''}
      ${field('Kunde', select('customer_id', [['0', 'Noch nicht zugeordnet'], ...customers.filter((x) => !x.archived || x.id === t.customer_id).map((x) => [x.id, x.name, x.number])], t.customer_id))}
      ${field('Priorität', select('priority', c.priorities, t.priority))}
      ${field('Zuständig', select('assignee_id', [['0', 'Noch niemand'], ...people(users, t.assignee_id)], t.assignee_id))}${field('Fällig am', input('due', t.due, { type: 'date' }))}
      ${check('date', 'Gleich einen Termin vereinbaren', false, 'Das Formular dafür öffnet sich nach dem Annehmen.')}`,
    save: async (f) => {
      await api('PUT', `/tickets/${id}`, { ...t, ...f, customer_id: Number(f.customer_id), assignee_id: Number(f.assignee_id) });
      await api('POST', `/tickets/${id}/accept`);
      toast(`${t.number} angenommen.`);
      if (f.date) setTimeout(() => editAppointment({ ticket: { id, assignee_id: Number(f.assignee_id) } }).then((ok) => ok && reload()).catch(oops));
    },
  });
}

export async function dispatch(page) {
  const [incoming, free] = await Promise.all([api('GET', '/tickets?state=incoming'), api('GET', '/tickets?assignee=-1')]);
  const waiting = free.filter((t) => t.accepted);
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Disposition</h1><p>Prüfen, was hereinkommt, und verteilen</p></div><div class="pk-actions"><a class="pk-btn pk-btn--plain" href="/calendar">${icon('calendar')} Einsatzplan</a></div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Eingang <span class="pk-count ${incoming.length ? 'pk-count--yellow' : ''}">${incoming.length}</span></h2></div>
      ${incoming.length ? incoming.map((t) => html`<div class="tk-service"><div class="tk-service__head"><div><b><a class="pk-link" href="/tickets/${t.id}">${t.title}</a></b> ${c.priorityBadge(t)}<small>${t.number} · ${t.customer || t.email || 'ohne Kunde'} · ${c.when(t.created)} · ${{ ai: 'E-Mail, von der KI gelesen', mail: 'E-Mail', alert: 'PK95 Monitoring', portal: 'Kundenportal' }[t.source] || 'von einem Techniker'}</small></div>
        <div class="pk-actions"><button type="button" class="pk-btn pk-btn--small" data-check="${t.id}">Prüfen</button></div></div><p class="tk-text tk-short">${t.description}</p></div>`) : c.empty('check', 'Alles geprüft', 'Neue Tickets aus E-Mail, Monitoring und von Technikern erscheinen hier.')}</section>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Angenommen, aber niemand zuständig</h2></div>${waiting.length ? ticketTable(waiting) : c.empty('user', 'Alles verteilt', 'Jedes angenommene Ticket hat einen Zuständigen.')}</section>`;
  page.addEventListener('click', async (e) => {
    const id = e.target.closest('[data-check]')?.dataset.check;
    if (id) try { if (await checkIncoming(id)) reload(); } catch (error) { oops(error); }
  });
}

const kinds = [['vacation', 'Urlaub'], ['training', 'Schulung'], ['away', 'Abwesend']];

/** The form of an absence. Who does not plan enters the own ones only. */
async function editAbsence(users, v, date) {
  const plan = can('plan');
  let drop = false;
  return dialog({
    title: v ? 'Abwesenheit ändern' : 'Abwesenheit eintragen', button: v ? 'Speichern' : 'Eintragen',
    body: html`${plan ? field('Wer?', select('user_id', people(users, v?.user_id), v?.user_id || state.user.id), { wide: true }) : ''}${field('Von', input('from', v?.from || date || c.isoDay(new Date()), { type: 'date', required: true }), { required: true })}${field('Bis einschließlich', input('to', v?.to || date || c.isoDay(new Date()), { type: 'date', required: true }), { required: true })}
      ${field('Art', select('kind', kinds, v?.kind || 'vacation'))}${field('Notiz', input('note', v?.note, { maxlength: 300 }), { help: 'Sehen alle Kollegen.' })}${v ? html`<div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="drop">Löschen</button></div>` : ''}`,
    ready: (el) => el.querySelector('form').addEventListener('submit', (e) => { drop = e.submitter?.value === 'drop'; }, true),
    save: async (f) => {
      if (drop) await api('DELETE', `/absences/${v.id}`); else await api(v ? 'PUT' : 'POST', v ? `/absences/${v.id}` : '/absences', { ...f, user_id: Number(f.user_id || state.user.id) });
      toast(drop ? 'Gelöscht.' : 'Gespeichert.');
    },
  });
}

/** Text to tell a customer about an appointment; a person sends it. */
export const appointmentText = (a) => `Guten Tag,\n\nwir haben für Sie einen Termin eingeplant: ${c.weekday(a.day)}, ${day(a.day)}, ${a.start} bis ${c.endOf(a.start, a.minutes)} Uhr. ${a.user} kommt zu Ihnen.\n\nPasst das nicht, antworten Sie einfach auf diese E-Mail.`;

export async function calendar(page, { query }) {
  const first = query.get('week') ? new Date(query.get('week') + 'T12:00') : new Date();
  first.setDate(first.getDate() - (first.getDay() + 6) % 7);
  const days = [...Array(7)].map((_, i) => { const d = new Date(first); d.setDate(d.getDate() + i); return c.isoDay(d); });
  const user = query.get('user') || '', users = await api('GET', '/users');
  const range = new URLSearchParams({ from: days[0], to: days[6], ...(user ? { user } : {}) }), [list, away] = await Promise.all([api('GET', '/appointments?' + range), api('GET', '/absences?' + range)]);
  const move = (n) => { const d = new Date(first); d.setDate(d.getDate() + n); return c.isoDay(d); };
  const link = (week, u = user) => '/calendar?' + new URLSearchParams({ ...(week ? { week } : {}), ...(u ? { user: u } : {}) });
  const shown = days.filter((d, i) => i < 5 || list.some((a) => a.day === d) || away.some((a) => a.from <= d && a.to >= d)); // a weekend without work needs no room
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Einsatzplan</h1><p>${day(days[0])} bis ${day(days[6])}</p></div><div class="pk-actions">
      <a class="pk-btn pk-btn--plain" href="${link(move(-7))}" aria-label="Woche davor">${icon('back')}</a><a class="pk-btn pk-btn--plain" href="${link('')}">Diese Woche</a><a class="pk-btn pk-btn--plain" href="${link(move(7))}" aria-label="Woche danach">${icon('arrow-right')}</a>
      <button type="button" class="pk-btn pk-btn--plain" data-away="">Abwesenheit</button>${can('plan') ? html`<button type="button" class="pk-btn" data-new="">${icon('plus')} Termin</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><form class="pk-filters"><select class="pk-input" name="user" aria-label="Wer">${c.options([['', 'Alle'], ...people(users)], user)}</select></form></div>
      <div class="tk-week" style="--tk-days: ${shown.length}">${shown.map((d) => { const l = list.filter((a) => a.day === d); return html`<section class="${d === c.isoDay(new Date()) ? 'tk-today' : ''}"><h3>${c.weekday(d)}<small>${day(d).slice(0, 6)}</small></h3>
        ${away.filter((a) => a.from <= d && a.to >= d).map((a) => can('plan') || a.user_id === state.user.id ? html`<button type="button" class="tk-away" data-away="${a.id}">${a.user}: ${c.nameIn(kinds, a.kind)}</button>` : html`<span class="tk-away">${a.user}: ${c.nameIn(kinds, a.kind)}</span>`)}
        ${l.map((a) => html`<div class="tk-date ${a.done ? 'tk-date--done' : ''}"><b class="tk-num">${a.start}–${c.endOf(a.start, a.minutes)}</b><a class="pk-link" href="/tickets/${a.ticket_id}">${a.customer || a.title}</a><small>${a.customer ? a.title : ''}</small><small>${a.address}</small>${a.note ? html`<small>${a.note}</small>` : ''}<span class="pk-tag">${a.user}</span>${dateBadge(a)}
          ${can('plan') ? html`<button type="button" class="pk-iconbtn" data-edit="${a.id}" aria-label="Termin ändern">${icon('pencil')}</button>` : ''}</div>`)}
        ${l.length ? '' : html`<p class="pk-muted">Frei</p>`}${can('plan') ? html`<button type="button" class="pk-link" data-new="${d}">Termin eintragen</button>` : ''}</section>`; })}</div></section>`;
  page.querySelector('form').addEventListener('change', (e) => go(link(query.get('week') || '', e.target.value), true));
  page.addEventListener('click', async (e) => {
    const add = e.target.closest('[data-new]'), edit = e.target.closest('[data-edit]'), gone = e.target.closest('[data-away]');
    if (gone) { try { if (await editAbsence(users, away.find((a) => String(a.id) === gone.dataset.away))) reload(); } catch (error) { oops(error); } return; }
    if (!add && !edit) return;
    try { if (await editAppointment(edit ? { a: list.find((a) => String(a.id) === edit.dataset.edit) } : { date: add.dataset.new })) reload(); } catch (error) { oops(error); }
  });
}
