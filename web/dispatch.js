// Dispatch: checking what comes in, assigning people, appointments with customers.
import * as c from './core.js';
import { go, reload, ticketTable, attachments, dateBadge, ticketChoice, onTicketChoice, newTicket } from './tickets.js';
import { fillDrives } from './roads.js';
import { sides, onSides } from './week.js';
const { html, icon, api, state, can, field, input, area, select, check, dialog, toast, oops, day } = c;

const people = (users, value) => users.filter((u) => u.active || u.id === value).map((u) => [u.id, u.name, u.role_names.join(', ')]);

/** The id of the chosen ticket; a new one is made once, also if saving takes a second try. */
function chosen() {
  let made = 0;
  return async (f, who) => {
    const fresh = newTicket(f, who);
    if (!fresh) return Number(f.ticket);
    if (!made) made = (await api('POST', '/tickets', fresh)).id;
    return made;
  };
}

/** The form of an appointment. Asks before somebody is sent to two places at once. */
export async function editAppointment({ ticket, a, date }) {
  const [users, open, customers] = await Promise.all([api('GET', '/users'), ...(ticket || a ? [[], []] : [api('GET', '/tickets'), api('GET', '/customers')])]), idOf = chosen();
  const v = a || { user_id: ticket?.assignee_id || '', day: date || '', start: '', note: '' };
  return dialog({
    title: a ? 'Termin ändern' : 'Termin vereinbaren', button: a ? 'Speichern' : 'Eintragen',
    body: html`${ticket || a ? '' : ticketChoice(open, customers)}
      ${field('Wer fährt hin?', select('user_id', [['', 'Bitte wählen'], ...people(users, v.user_id)], v.user_id, { required: true }), { required: true, wide: true })}
      <div class="pk-form__wide tk-when">${field('Datum', input('day', v.day, { type: 'date', required: true }), { required: true })}${field('Von', input('start', v.start, { type: 'time', required: true }), { required: true })}${field('Bis', input('end', a ? c.endOf(a.start, a.minutes) : '', { type: 'time', required: true }), { required: true })}</div>
      ${field('Notiz', input('note', v.note, { maxlength: 1000, placeholder: 'Zum Beispiel: Schlüssel beim Hausmeister' }), { wide: true })}`,
    ready: (el) => onTicketChoice(el.querySelector('form')),
    save: async (f) => {
      const id = a ? 0 : ticket?.id || await idOf(f, Number(f.user_id));
      const send = (force) => api(a ? 'PUT' : 'POST', a ? `/appointments/${a.id}` : `/tickets/${id}/appointments`, { ...f, user_id: Number(f.user_id), force });
      try { await send(false); } catch (error) {
        if (!error.fields?.overlap) throw error;
        if (!await window.pk95ui.confirm({ title: 'Termin überschneidet sich', text: `${error.message}. Trotzdem eintragen?`, button: 'Trotzdem eintragen', tone: 'blue' })) throw new c.Problem('Wähle eine andere Zeit oder Person.');
        await send(true);
      }
      toast(a ? 'Gespeichert.' : 'Termin eingetragen.');
    },
  });
}

const shortDay = (iso) => `${c.weekday(iso).slice(0, 2)}, ${day(iso).slice(0, 6)}`;
/** Whether somebody may change an entry of the calendar: dispatchers all, others the time they reserved for themselves. */
export const mayPlan = (a) => can('plan') || (can('work') && a.kind === 'work' && a.user_id === state.user.id);

/** Reserves time for working on a ticket. a: an entry to change; ticket: a detail, or nothing to choose one. */
export async function planWork({ ticket, a, date }) {
  const plan = can('plan'), [users, open, customers] = await Promise.all([api('GET', '/users'), ...(ticket || a ? [[], []] : [api('GET', '/tickets'), api('GET', '/customers')])]), idOf = chosen();
  const left = ticket ? Math.max(0, ticket.planned - ticket.minutes - ticket.reserved) : 0;
  let parts = [], spread = false;
  return dialog({
    title: a ? 'Eingeplante Zeit ändern' : 'Zeit einplanen', button: a ? 'Speichern' : 'Einplanen',
    body: html`${ticket || a ? '' : ticketChoice(open, customers)}
      ${ticket ? field('Aufwand insgesamt', input('planned', c.plainHours(ticket.planned), { inputmode: 'decimal', placeholder: 'Stunden, zum Beispiel 4' }), { wide: true, help: `Wie lange das Ticket voraussichtlich dauert.${ticket.minutes ? ` Bisher ${c.hours(ticket.minutes)} gearbeitet.` : ''}` }) : ''}
      ${plan ? field('Für wen?', select('user_id', people(users, a?.user_id), a?.user_id || ticket?.assignee_id || state.user.id), { wide: true }) : ''}
      ${field('Dauer (Stunden)', input('hours', c.plainHours(a ? a.minutes : left || 60), { inputmode: 'decimal', required: true }), { required: true, wide: true })}
      ${a ? '' : html`<div class="pk-form__wide pk-field"><span class="pk-label">Freie Zeiten</span><div class="pk-actions" data-slots></div><ul class="pk-bullets" data-parts hidden></ul></div>`}
      <div class="pk-form__wide tk-when" data-when>${field('Datum', input('day', a?.day || date || '', { type: 'date' }))}${field('Beginn', input('start', a?.start || '', { type: 'time' }))}</div>
      ${ticket ? html`<p class="pk-help pk-form__wide">Ohne Datum wird nur der Aufwand festgehalten.</p>` : ''}
      ${field('Notiz', input('note', a?.note, { maxlength: 1000 }), { wide: true, help: 'Der Kunde sieht eingeplante Zeit nicht.' })}`,
    ready: (el) => {
      if (a) return;
      onTicketChoice(el.querySelector('form'));
      const form = el.querySelector('form'), slots = el.querySelector('[data-slots]'), when = el.querySelector('[data-when]'), pieces = el.querySelector('[data-parts]');
      let run = 0;
      const suggest = async () => {
        const mine = ++run;
        let minutes = 0;
        try { minutes = c.minutesOf(form.elements.hours.value, 'hours'); } catch { /* still typing */ }
        spread = false;
        when.hidden = false;
        pieces.hidden = true;
        if (!minutes) { slots.innerHTML = ''; return; }
        const d = await api('GET', '/free?' + new URLSearchParams({ user: form.elements.user_id?.value || state.user.id, minutes, from: date || '' }));
        if (mine !== run) return;
        parts = d.parts;
        slots.innerHTML = html`${d.slots.map((s) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-slot="${s.day} ${s.start}">${shortDay(s.day)}, ${s.start}</button>`)}${parts.length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-spread aria-pressed="false">${new Set(parts.map((s) => s.day)).size > 1 ? `Auf ${new Set(parts.map((s) => s.day)).size} Tage verteilen` : `In ${parts.length} Teilen`}</button>` : ''}
          ${d.slots.length || parts.length ? '' : html`<span class="pk-muted">In den nächsten Wochen ist so viel Zeit nicht frei. Wähle selbst einen Tag.</span>`}`;
      };
      const again = c.later(() => suggest().catch(oops));
      form.elements.hours.addEventListener('input', again);
      form.elements.user_id?.addEventListener('change', again);
      form.elements.planned?.addEventListener('change', () => { try { const rest = c.minutesOf(form.elements.planned.value, 'planned') - ticket.minutes - ticket.reserved; if (rest > 0) { form.elements.hours.value = c.plainHours(rest); again(); } } catch { /* the server says it */ } });
      slots.addEventListener('click', (e) => {
        const b = e.target.closest('button');
        if (!b) return;
        spread = 'spread' in b.dataset;
        slots.querySelectorAll('button').forEach((x) => x.setAttribute('aria-pressed', String(x === b)));
        when.hidden = spread;
        pieces.hidden = !spread;
        pieces.innerHTML = html`${parts.map((s) => html`<li>${shortDay(s.day)}, ${s.start} bis ${c.endOf(s.start, s.minutes)} Uhr</li>`)}`;
        if (spread) return;
        for (const [k, v] of [['day', b.dataset.slot.slice(0, 10)], ['start', b.dataset.slot.slice(11)]]) { form.elements[k].value = v; form.elements[k].dispatchEvent(new Event('change', { bubbles: true })); }
      });
      suggest().catch(oops);
    },
    save: async (f) => {
      const minutes = c.minutesOf(f.hours, 'hours'), who = Number(f.user_id || a?.user_id || state.user.id);
      if (ticket && c.minutesOf(f.planned, 'planned') !== ticket.planned) await api('PUT', `/tickets/${ticket.id}/planned`, { minutes: c.minutesOf(f.planned, 'planned') });
      const list = spread ? parts : f.day || f.start ? [{ day: f.day, start: f.start, minutes }] : [];
      if (!list.length && ticket) { toast('Aufwand gespeichert.'); return; }
      if (!list.length || list.some((x) => !x.day || !x.start || !x.minutes)) throw new c.Problem('Bitte prüfe die Eingaben.', !f.day && !spread ? { day: 'Bitte einen Tag wählen.' } : !f.start && !spread ? { start: 'Bitte eine Uhrzeit wählen.' } : { hours: 'Bitte eine Dauer eingeben.' });
      const id = ticket?.id || a?.ticket_id || await idOf(f, who);
      for (const x of list) {
        const [h, m] = x.start.split(':').map(Number);
        if (h * 60 + m + x.minutes >= 1440) throw new c.Problem('Bitte prüfe die Eingaben.', { hours: 'So lange geht es an einem Tag nicht. Wähle „Verteilen“ oder plane mehrere Teile.' });
        const send = (force) => api(a ? 'PUT' : 'POST', a ? `/appointments/${a.id}` : `/tickets/${id}/appointments`, { kind: 'work', user_id: who, day: x.day, start: x.start, end: c.endOf(x.start, x.minutes), note: f.note, force });
        try { await send(false); } catch (error) {
          if (!error.fields?.overlap) throw error;
          if (!await window.pk95ui.confirm({ title: 'Da ist schon etwas eingetragen', text: `${error.message}. Trotzdem einplanen?`, button: 'Trotzdem einplanen', tone: 'blue' })) throw new c.Problem('Wähle eine andere Zeit.');
          await send(true);
        }
      }
      toast(a ? 'Gespeichert.' : list.length > 1 ? `Eingeplant, ${list.length} Teile.` : 'Eingeplant.');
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
      <button type="button" class="pk-btn pk-btn--plain" data-away="">Abwesenheit</button>${can('work', 'plan') ? html`<button type="button" class="pk-btn pk-btn--plain" data-work="">${icon('clock')} Zeit einplanen</button>` : ''}${can('plan') ? html`<button type="button" class="pk-btn" data-new="">${icon('plus')} Termin</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head">${sides('')}<form class="pk-filters"><select class="pk-input" name="user" aria-label="Wer">${c.options([['', 'Alle'], ...people(users)], user)}</select></form></div>
      <div class="tk-week" style="--tk-days: ${shown.length}">${shown.map((d) => { const l = list.filter((a) => a.day === d); return html`<section class="${d === c.isoDay(new Date()) ? 'tk-today' : ''}"><h3>${c.weekday(d)}<small>${day(d).slice(0, 6)}</small></h3>
        ${away.filter((a) => a.from <= d && a.to >= d).map((a) => can('plan') || a.user_id === state.user.id ? html`<button type="button" class="tk-away" data-away="${a.id}">${a.user}: ${c.nameIn(kinds, a.kind)}</button>` : html`<span class="tk-away">${a.user}: ${c.nameIn(kinds, a.kind)}</span>`)}
        ${l.map((a) => html`<div class="tk-date ${a.done ? 'tk-date--done' : ''} ${a.kind === 'work' ? 'tk-date--work' : ''}"><b class="tk-num">${a.start}–${c.endOf(a.start, a.minutes)}</b><a class="pk-link" href="/tickets/${a.ticket_id}">${a.customer || a.title}</a><small>${a.customer ? a.title : ''}</small>${a.kind === 'work' ? html`<small>Arbeitszeit</small>` : html`<small>${a.address}</small><small data-drive="${a.id}" data-start="${a.start}" hidden></small>`}${a.note ? html`<small>${a.note}</small>` : ''}<span class="pk-tag">${a.user}</span>${dateBadge(a)}
          ${mayPlan(a) ? html`<button type="button" class="pk-iconbtn" data-edit="${a.id}" aria-label="${a.kind === 'work' ? 'Eingeplante Zeit' : 'Termin'} ändern">${icon('pencil')}</button><button type="button" class="pk-iconbtn" data-gone="${a.id}" aria-label="${a.kind === 'work' ? 'Eingeplante Zeit entfernen' : 'Termin absagen'}">${icon('trash')}</button>` : ''}</div>`)}
        ${l.length ? '' : html`<p class="pk-muted">Frei</p>`}${can('plan') ? html`<button type="button" class="pk-link" data-new="${d}">Termin eintragen</button>` : ''}${can('work', 'plan') && d >= c.isoDay(new Date()) ? html`<button type="button" class="pk-link" data-work="${d}">Zeit einplanen</button>` : ''}</section>`; })}</div></section>`;
  page.querySelector('form').addEventListener('change', (e) => go(link(query.get('week') || '', e.target.value), true));
  page.addEventListener('click', async (e) => {
    const add = e.target.closest('[data-new]'), edit = e.target.closest('[data-edit]'), gone = e.target.closest('[data-away]');
    if (gone) { try { if (await editAbsence(users, away.find((a) => String(a.id) === gone.dataset.away))) reload(); } catch (error) { oops(error); } return; }
    const work = e.target.closest('[data-work]'), drop = e.target.closest('[data-gone]')?.dataset.gone, a = edit && list.find((x) => String(x.id) === edit.dataset.edit);
    if (drop) {
      const x = list.find((one) => String(one.id) === drop), own = x.kind === 'work';
      try { if (await window.pk95ui.confirm({ title: own ? 'Eingeplante Zeit entfernen?' : 'Termin absagen?', text: own ? 'Das Ticket bleibt, wie es ist.' : 'Dem Kunden musst du selbst Bescheid geben.', button: own ? 'Entfernen' : 'Absagen' })) { await api('DELETE', `/appointments/${x.id}`); toast('Entfernt.'); reload(); } } catch (error) { oops(error); }
      return;
    }
    if (!add && !edit && !work) return;
    try { if (await (work ? planWork({ date: work.dataset.work }) : a?.kind === 'work' ? planWork({ a }) : editAppointment(a ? { a } : { date: add.dataset.new }))) reload(); } catch (error) { oops(error); }
  });
  onSides(page);
  fillDrives(page);
}
