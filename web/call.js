// Taking a call: a clock and a place to type, then a ticket with its time. What is typed stays in
// this browser until it is saved or thrown away, also over a reload.
import * as c from './core.js';
const { html, icon, api, state, field, input, area, select, check, dialog, toast, oops, hours, can } = c;

const key = 'pk95ticket.call';
let call = null, ticking;
const go = (path) => document.dispatchEvent(new CustomEvent('tk-go', { detail: { path } }));
const now = () => Math.floor(Date.now() / 1000);
const seconds = () => (call.end || now()) - call.start;
const clock = () => `${Math.floor(seconds() / 60)}:${String(seconds() % 60).padStart(2, '0')}`;
const keep = () => { try { if (call) localStorage.setItem(key, JSON.stringify(call)); else localStorage.removeItem(key); } catch { /* then only until the page is left */ } draw(); };

function draw() {
  const b = document.getElementById('call');
  if (b) {
    b.classList.toggle('tk-oncall', !!call);
    b.setAttribute('aria-label', call ? 'Zurück zum Anruf' : 'Anruf annehmen');
    b.querySelector('span').textContent = call ? clock() : '';
  }
  document.querySelectorAll('[data-callclock]').forEach((x) => { if (call) x.textContent = clock(); });
  clearInterval(ticking);
  if (call && !call.end) ticking = setInterval(draw, 1000);
}
/** Finds a call that was not finished, after the page was loaded. */
export function resumeCall() {
  try { const v = JSON.parse(localStorage.getItem(key)); call = v?.user === state.user.id ? v : null; } catch { call = null; }
  draw();
}
/** Signing out leaves nothing of a customer behind. */
export function dropCall() { call = null; keep(); }

/** The one customer whose name stands in the notes. Words that several of them have say nothing. */
function guess(notes, customers) {
  const words = (x) => new Set(`${x.name} ${x.contact}`.toLowerCase().match(/[\p{L}\d]{4,}/gu) || []), count = new Map();
  for (const x of customers) for (const w of words(x)) count.set(w, (count.get(w) || 0) + 1);
  const said = new Set(notes.toLowerCase().match(/[\p{L}\d]{4,}/gu) || []);
  const found = customers.filter((x) => [...words(x)].some((w) => count.get(w) === 1 && said.has(w)));
  return found.length === 1 ? found[0] : null;
}

export async function openCall() {
  if (document.querySelector('.tk-call')) return;
  const customers = (await api('GET', '/customers')).filter((x) => !x.archived);
  if (!call) { call = { user: state.user.id, start: now(), end: 0, notes: '', customer: '', ticket: '' }; keep(); }
  const el = document.createElement('dialog');
  el.className = 'pk-dialog tk-call';
  el.setAttribute('aria-label', 'Anruf');
  el.innerHTML = html`<div class="pk-dialog__head"><h2 class="pk-dialog__title">${icon('phone')} Anruf <span class="tk-num" data-callclock>${clock()}</span></h2><button type="button" class="pk-iconbtn" data-pk-close aria-label="Schließen, der Anruf läuft weiter">${icon('x')}</button></div>
    <form><div class="pk-dialog__body"><div class="pk-form">
      ${field('Stichworte', area('notes', call.notes, { rows: 8, maxlength: 20000, placeholder: state.settings.ai_call ? 'Tipp einfach mit, zum Beispiel:\nfrau klein, drucker empfang geht nicht, papierstau\nrückruf 030 5550120' : 'Die erste Zeile wird der Titel.' }), { wide: true, help: state.settings.ai_call ? 'Daraus macht die KI ein Ticket. Schreib keine Passwörter hinein.' : '' })}
      ${field('Kunde', select('customer', [['', 'Noch offen'], ...customers.map((x) => [x.id, x.name, x.number])], call.customer, { 'data-pk-search': 'ja' }), { wide: true })}
      <div class="pk-form__wide" data-about hidden>${field('Worum geht es?', select('ticket', [['', 'Neues Ticket']], ''))}</div>
      <p class="pk-help pk-form__wide" data-who></p></div></div>
    <div class="pk-dialog__foot"><button type="button" class="pk-btn pk-btn--plain" data-throw>${icon('trash')} Verwerfen</button><button type="submit" class="pk-btn">${call.end ? 'Weiter' : 'Anruf beenden'}</button></div></form>`;
  const form = el.querySelector('form'), about = el.querySelector('[data-about]'), who = el.querySelector('[data-who]');
  const known = async () => {
    const x = customers.find((one) => String(one.id) === form.elements.customer.value);
    who.textContent = x ? [x.contact, x.phone, x.note].filter(Boolean).join(' · ') : '';
    const open = x ? await api('GET', `/tickets?customer=${x.id}`) : [];
    if (String(x?.id || '') !== form.elements.customer.value) return; // somebody chose another one meanwhile
    form.elements.ticket.innerHTML = html`${c.options([['', 'Neues Ticket'], ...open.map((t) => [t.id, `${t.number} ${t.title}`, c.nameIn(c.statuses, t.status)])], call?.ticket || '')}`.toString();
    about.hidden = !open.length;
  };
  form.addEventListener('input', () => { call.notes = form.elements.notes.value; keep(); });
  form.addEventListener('change', (e) => {
    if (e.target.name === 'customer') { call.customer = e.target.value; call.ticket = ''; known().catch(oops); }
    if (e.target.name === 'ticket') call.ticket = e.target.value;
    keep();
  });
  el.querySelector('[data-throw]').addEventListener('click', async () => {
    if (call.notes.trim() && !await window.pk95ui.confirm({ title: 'Anruf verwerfen?', text: 'Deine Stichworte und die Zeit sind dann weg.', button: 'Verwerfen' })) return;
    call = null;
    keep();
    el.close();
  });
  c.onSubmit(form, async (f, button) => {
    if (!call.end) call.end = now();
    keep();
    const ticket = call.ticket && Number(call.ticket);
    let draft = call.draft;
    if (!ticket && (!draft || draft.of !== call.notes)) {
      if (!call.notes.trim()) throw new c.Problem('Bitte prüfe die Eingaben.', { notes: 'Schreib zuerst ein paar Stichworte.' });
      button.textContent = state.settings.ai_call ? 'KI denkt nach …' : 'Einen Moment …';
      try { draft = { ...await api('POST', '/calls/draft', { notes: call.notes, start: call.start, minutes: Math.max(1, Math.round(seconds() / 60)) }), of: call.notes }; } finally { button.textContent = 'Weiter'; }
      call.draft = draft;
      keep();
    }
    const guessed = !call.customer && !ticket ? guess(call.notes, customers) : null;
    const done = await finish(draft || {}, ticket, customers, guessed);
    if (done) { el.close(); go(`/tickets/${done}`); }
  });
  el.addEventListener('close', (e) => { if (e.target === el) el.remove(); });
  document.body.append(el);
  el.showModal();
  draw();
  form.elements.notes.focus();
  known().catch(oops);
}

/** The ticket and its time, to be checked. Resolves to the id of the ticket. */
async function finish(d, ticket, customers, guessed) {
  const [services, users, d0] = await Promise.all([api('GET', '/services'), api('GET', '/users'), ticket ? api('GET', `/tickets/${ticket}`) : null]);
  const at = (s) => new Date(s * 1000), time = (x) => x.toTimeString().slice(0, 5), from = time(at(call.start)), plan = can('plan');
  const minutes = Math.max(1, Math.round(seconds() / 60)), hourly = services.filter((s) => s.unit === 'hour' && !s.archived), chosen = customers.find((x) => x.id === Number(call.customer)) || guessed;
  const service = d.service_id || d0?.positions.find((p) => p.unit === 'hour')?.service_id || hourly[0]?.id || 0;
  let id = 0;
  await dialog({
    title: ticket ? `Anruf zu ${d0.number}` : 'Ticket aus dem Anruf', wide: true, button: ticket ? 'Eintragen' : 'Anlegen',
    body: html`${d.problem ? html`<div class="pk-note pk-note--yellow pk-form__wide"><div><b>Die KI konnte nicht helfen</b>${d.problem} Deine Stichworte stehen unten.</div></div>` : ''}
      ${ticket ? html`<p class="pk-form__wide">Deine Stichworte kommen als interne Notiz in „${d0.title}“.</p>` : html`${field('Titel', input('title', d.title, { required: true, maxlength: 200 }), { required: true, wide: true })}
      ${field('Kunde', select('customer_id', [['0', 'Noch nicht zugeordnet'], ...customers.map((x) => [x.id, x.name, x.number])], chosen?.id || 0, { 'data-pk-search': 'ja' }), { help: guessed ? 'Aus deinen Stichworten erkannt. Stimmt das?' : '' })}
      ${field('Zuständig', select('assignee_id', [['0', 'Niemand'], ...users.filter((u) => u.active && (plan || u.id === state.user.id)).map((u) => [u.id, u.name])], can('work') ? state.user.id : 0))}
      ${field('Beschreibung', area('description', d.description, { rows: 6 }), { wide: true })}
      ${field('Priorität', select('priority', c.priorities, d.priority))}${field('Fällig am', input('due', d.due, { type: 'date' }))}
      ${field('Ansprechpartner', input('contact', d.contact || chosen?.contact))}${field('Telefon', input('phone', d.phone || chosen?.phone, { type: 'tel' }))}
      ${field('E-Mail', input('email', chosen?.email, { type: 'email' }), { wide: true })}${check('solved', 'Am Telefon gelöst', d.solved, 'Das Ticket ist dann gleich erledigt.')}`}
      <fieldset class="pk-group pk-form__wide"><legend>Zeit, ${hours(minutes)}</legend><div class="pk-form">${field('Leistung', select('service_id', [['0', 'Keine Zeit eintragen'], ...hourly.map((s) => [s.id, s.name])], service), { wide: true, help: hourly.length ? '' : 'Im Katalog gibt es noch keine Leistung nach Zeit.' })}
        <div class="pk-form__wide tk-when">${field('Datum', input('day', c.isoDay(at(call.start)), { type: 'date', required: true }))}${field('Von', input('start', from, { type: 'time', required: true }))}${field('Bis', input('end', c.endOf(from, minutes), { type: 'time', required: true }))}</div>
        ${field('Was wurde gemacht?', input('work', d.work, { maxlength: 1000 }), { wide: true })}</div></fieldset>`,
    ready: (el) => {
      const form = el.querySelector('form');
      let before = chosen;
      // contact, telephone and address of another customer must not stay behind
      form.elements.customer_id?.addEventListener('change', () => {
        const x = customers.find((one) => String(one.id) === form.elements.customer_id.value);
        for (const k of ['contact', 'phone', 'email']) if (!form.elements[k].value || form.elements[k].value === before?.[k]) form.elements[k].value = x?.[k] || '';
        before = x;
      });
    },
    save: async (f) => {
      const body = { ...f, notes: call.notes, ticket_id: ticket || 0, service_id: Number(f.service_id), customer_id: Number(f.customer_id || 0), assignee_id: Number(f.assignee_id || 0) };
      ({ id } = await api('POST', '/calls', body));
      call = null;
      keep();
      toast(ticket ? 'Eingetragen.' : 'Ticket angelegt.');
    },
  });
  return id;
}
document.addEventListener('click', (e) => { if (e.target.closest('#call')) openCall().catch(oops); });
