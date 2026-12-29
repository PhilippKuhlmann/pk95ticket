// The calendar: what is planned and what was recorded, side by side in one week, and the working hours nobody
// knows anything about.
import * as c from './core.js';
import { go, reload, recordTime, dateBadge } from './tickets.js';
import { planWork, editAppointment, editAbsence, mayPlan, kinds } from './dispatch.js';
import { fillDrives, navigation } from './roads.js';
const { html, icon, api, state, can, field, input, check, dialog, toast, oops, hours, day } = c;

const clock = (m) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
const typed = (m) => m >= 1440 ? '00:00' : clock(m);
const weekdays = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'];
/** When somebody works, for every day of the week. */
export async function editHours(user) {
  const [now, business] = await Promise.all([api('GET', `/users/${user.id}/hours`), can('admin') ? api('GET', '/settings').then((d) => d.settings.hours) : null]);
  const row = (v, i) => html`<div class="tk-shift"><b>${weekdays[i]}</b>${[['from', 'von'], ['to', 'bis'], ['break_from', 'Pause von'], ['break_to', 'Pause bis']].map(([k, label]) => html`<label><span>${label}</span><input class="pk-input" type="time" name="${k}:${i}" value="${v[k]}" aria-label="${weekdays[i]} ${label}"></label>`)}</div>`;
  return dialog({
    title: `Arbeitszeiten von ${user.name}`, wide: true,
    body: html`<div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-copy>${icon('copy')} Montag auf Dienstag bis Freitag übertragen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-usual>8 bis 17 Uhr, Pause 12 bis 13 Uhr</button></div>
      <div class="pk-form__wide pk-stack">${now.map(row)}</div><p class="pk-help pk-form__wide">Leer heißt frei. Feiertage und Abwesenheiten zählen von selbst nicht mit. Freie Zeiten beim Einplanen richten sich auch danach.</p>`,
    ready: (el) => {
      const form = el.querySelector('form'), put = (i, v) => { for (const k of ['from', 'to', 'break_from', 'break_to']) { const x = form.elements[`${k}:${i}`]; x.value = v[k]; x.dispatchEvent(new Event('change', { bubbles: true })); } };
      const monday = () => Object.fromEntries(['from', 'to', 'break_from', 'break_to'].map((k) => [k, form.elements[`${k}:0`].value]));
      el.querySelector('[data-copy]').addEventListener('click', () => { for (let i = 1; i < 5; i++) put(i, monday()); });
      el.querySelector('[data-usual]').addEventListener('click', () => { for (let i = 0; i < 5; i++) put(i, { from: business?.[i].from || '08:00', to: business?.[i].to || '17:00', break_from: '12:00', break_to: '13:00' }); });
      if (business?.[0].from) el.querySelector('[data-usual]').textContent = 'Wie die Geschäftszeiten, Pause 12 bis 13 Uhr';
    },
    save: async (f) => { await api('PUT', `/users/${user.id}/hours`, now.map((_, i) => Object.fromEntries(['from', 'to', 'break_from', 'break_to'].map((k) => [k, f[`${k}:${i}`]])))); toast('Gespeichert.'); },
  });
}

/** Explains time without a ticket. b: a gap to fill, or an entry to change. */
async function otherTime(date, b) {
  const known = b?.kind === 'other';
  let drop = false;
  return dialog({
    title: known ? 'Zeit ohne Ticket' : 'Ohne Ticket festhalten', button: 'Speichern',
    body: html`<div class="pk-actions pk-form__wide">${['Büro', 'Besprechung', 'Weiterbildung', 'Längere Pause'].map((x) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-what="${x}">${x}</button>`)}</div>
      ${field('Was war es?', input('note', b?.note, { required: true, maxlength: 300 }), { required: true, wide: true })}
      <div class="pk-form__wide tk-when">${field('Datum', input('day', date, { type: 'date', required: true }))}${field('Von', input('start', b ? typed(b.from) : '', { type: 'time', required: true }))}${field('Bis', input('end', b ? typed(b.to) : '', { type: 'time', required: true }))}</div>
      ${check('work', 'Zählt als Arbeitszeit', known ? b.work : true, 'Wird nie berechnet und steht in keinem Bericht.')}${known ? html`<div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="drop">${icon('trash')} Löschen</button></div>` : ''}`,
    ready: (el) => {
      const form = el.querySelector('form');
      form.addEventListener('submit', (e) => { drop = e.submitter?.value === 'drop'; }, true);
      el.addEventListener('click', (e) => { const x = e.target.closest('[data-what]')?.dataset.what; if (!x) return; form.elements.note.value = x; form.elements.work.checked = x !== 'Längere Pause'; form.elements.note.dispatchEvent(new Event('input', { bubbles: true })); });
    },
    save: async (f) => { if (drop) await api('DELETE', `/other-times/${b.id}`); else await api(known ? 'PUT' : 'POST', known ? `/other-times/${b.id}` : '/other-times', f); toast(drop ? 'Gelöscht.' : 'Gespeichert.'); },
  });
}

/** The working hours in a few words: what is the same on days in a row is said once. */
function brief(week) {
  const groups = [];
  week.forEach((v, i) => {
    if (!v.from) return;
    const text = `${v.from}–${v.to}${v.break_from ? `, Pause ${v.break_from}–${v.break_to}` : ''}`, last = groups.at(-1);
    if (last && last.text === text && last.to === i - 1) last.to = i; else groups.push({ from: i, to: i, text });
  });
  return groups.map((g) => `${weekdays[g.from].slice(0, 2)}${g.to > g.from ? `–${weekdays[g.to].slice(0, 2)}` : ''} ${g.text}`);
}

/** The working hours of everybody, to look at and to change. Resolves to true if something changed. */
async function allHours(users) {
  const staff = users.filter((u) => u.active);
  if (staff.length === 1) return editHours(staff[0]);
  for (let changed = false; ;) {
    const weeks = await Promise.all(staff.map((u) => api('GET', `/users/${u.id}/hours`)));
    let chosen = null;
    await dialog({
      title: 'Arbeitszeiten', body: html`<ul class="tk-staff pk-form__wide">${staff.map((u, i) => { const lines = brief(weeks[i]); return html`<li><div><b>${u.name}</b>${lines.length ? lines.map((l) => html`<small>${l}</small>`) : html`<small class="tk-bad">Noch nicht eingetragen</small>`}</div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-person="${u.id}" aria-label="Arbeitszeiten von ${u.name} ${lines.length ? 'ändern' : 'eintragen'}">${lines.length ? 'Ändern' : 'Eintragen'}</button></li>`; })}</ul>`,
      ready: (el) => el.addEventListener('click', (e) => { const b = e.target.closest('[data-person]'); if (b) { chosen = staff.find((u) => String(u.id) === b.dataset.person); el.close(); } }),
    });
    if (!chosen) return changed;
    if (await editHours(chosen)) changed = true;
  }
}

/** The number of the week that begins on this Monday: that of its Thursday. */
const weekNumber = (monday) => {
  const d = new Date(Date.UTC(monday.getFullYear(), monday.getMonth(), monday.getDate() + 3));
  return Math.ceil(((d - Date.UTC(d.getUTCFullYear(), 0, 1)) / 864e5 + 1) / 7);
};

/** Records a time on a ticket that is known, or on one to choose. */
const record = async (date, b) => {
  const preset = { day: date, start: clock(b.from), end: typed(b.to) };
  return recordTime(b.ticket_id ? { ticket: await api('GET', `/tickets/${b.ticket_id}`), preset } : { preset });
};

const span = (b) => `${clock(b.from)}–${clock(b.to)}`;
const traces = (h) => `${clock(h.at)} ${h.what}${h.more ? ` und ${h.more === 1 ? 'eine weitere Spur' : `${h.more} weitere Spuren`}` : ''}`;
/** Records the time of a hint: everything is filled in, a person looks at it and saves it. */
export const recordHint = async (date, h) => recordTime({ ticket: await api('GET', `/tickets/${h.ticket_id}`), preset: { day: date, start: clock(h.from), end: typed(h.to), note: h.note } });
export const hintLine = (h, button, date) => html`<div class="tk-hint"><div><b>${h.title}</b><small>${date ? `${c.weekday(date).slice(0, 2)}, ${day(date).slice(0, 6)}, ` : ''}${span(h)} Uhr</small><small>${[h.number, h.customer, traces(h)].filter(Boolean).join(' · ')}</small></div>${button}</div>`;

/** A gap: what the own traces say it was, or something else. */
async function fill(date, b) {
  if (!b.hints?.length) return record(date, b);
  let chosen = null;
  await dialog({
    title: `Was war am ${c.weekday(date)}, ${span(b)}?`,
    body: html`<div class="pk-form__wide pk-stack"><p class="pk-muted">In dieser Zeit hast du in ${b.hints.length === 1 ? 'einem Ticket' : 'diesen Tickets'} etwas gemacht. Von und Bis sind geschätzt, du kannst sie gleich noch ändern.</p>
      ${b.hints.map((h, i) => hintLine(h, html`<button type="button" class="pk-btn pk-btn--small" data-hint="${i}" aria-label="${span(h)} auf ${h.title} eintragen">Eintragen</button>`))}</div>
      <div class="pk-actions pk-form__wide"><button type="button" class="pk-btn pk-btn--plain" data-hint="ticket">Anderes Ticket</button><button type="button" class="pk-btn pk-btn--plain" data-hint="none">Kein Ticket</button></div>`,
    ready: (el) => el.addEventListener('click', (e) => { const x = e.target.closest('[data-hint]')?.dataset.hint; if (x) { chosen = x; el.close(); } }),
  });
  if (chosen === null) return false;
  return chosen === 'ticket' ? record(date, b) : chosen === 'none' ? otherTime(date, b) : recordHint(date, b.hints[Number(chosen)]);
}
const sure = (title, text, button) => window.pk95ui.confirm({ title, text, button });

/** Everything about one entry, and what can be done with it. Resolves to true if something changed. */
async function show(date, b, mine) {
  const a = b.date, plan = b.kind === 'plan', work = a?.kind === 'work', edit = plan ? mayPlan(a) : !b.locked && (mine || can('judge'));
  const rows = [['Kunde', b.customer], ['Wer', a?.user], ['Adresse', plan && !work ? a.address : ''], [plan ? 'Notiz' : 'Gemacht', b.note], ['Geplant war', b.planned]].filter(([, v]) => v);
  let chosen = '';
  await dialog({
    title: b.title, body: html`<div class="pk-form__wide"><p><b>${c.weekday(date)}, ${day(date)}, ${span(b)} Uhr</b><br>${plan ? work ? 'Eingeplante Arbeitszeit' : 'Termin beim Kunden' : `Erfasst, ${hours(b.minutes)}`} · <a class="pk-link" href="/tickets/${b.ticket_id}" data-act="">${b.number}</a> ${plan && !work ? dateBadge(a) : ''}</p>
      ${plan && !work ? html`<p data-drive="${b.id}" data-start="${a.start}" hidden></p>` : ''}${rows.length ? html`<dl class="pk-kv">${rows.map(([k, v]) => html`<div><dt>${k}</dt><dd>${v}</dd></div>`)}</dl>` : ''}
      ${b.open ? html`<div class="pk-note pk-note--yellow"><div><b>Noch keine Zeit eingetragen</b>Das war geplant und ist vorbei.</div></div>` : ''}${b.locked ? html`<p class="pk-muted">Schon übergeben, nichts mehr zu ändern.</p>` : ''}</div>
      <div class="pk-actions pk-form__wide">${plan && mine && !b.recorded && can('work', 'plan', 'judge') && date <= c.isoDay(new Date()) ? html`<button type="button" class="pk-btn pk-btn--small" data-act="record">${icon('clock')} Zeit eintragen</button>${b.open ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="none">Keine Zeit nötig</button>` : ''}` : ''}
        <button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="ticket">Zum Ticket</button>${plan && !work && a.address ? html`<a class="pk-btn pk-btn--plain pk-btn--small" href="${navigation(a.address)}" target="_blank" rel="noopener noreferrer">${icon('external')} Navigation</a>` : ''}
        ${edit ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="edit">${icon('pencil')} Ändern</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="drop">${icon('trash')} ${plan && !work ? 'Absagen' : 'Entfernen'}</button>` : ''}</div>`,
    ready: (el) => { fillDrives(el); el.addEventListener('click', (e) => { const x = e.target.closest('[data-act]'); if (!x || !x.dataset.act) { if (x) el.close(); return; } chosen = x.dataset.act; el.close(); }); },
  });
  if (chosen === 'ticket') go(`/tickets/${b.ticket_id}`);
  if (chosen === 'record') return record(date, b);
  if (chosen === 'none') { await api('POST', '/day/no-time', { ticket: b.ticket_id, day: date }); toast('Gemerkt, hier fehlt nichts.'); return true; }
  if (chosen === 'edit') {
    if (plan) return work ? planWork({ a }) : editAppointment({ a });
    const ticket = await api('GET', `/tickets/${b.ticket_id}`);
    return recordTime({ ticket, time: ticket.positions.flatMap((p) => p.times).find((x) => x.id === b.id) });
  }
  if (chosen === 'drop') {
    if (!await (plan ? work ? sure('Eingeplante Zeit entfernen?', 'Das Ticket bleibt, wie es ist.', 'Entfernen') : sure('Termin absagen?', 'Dem Kunden musst du selbst Bescheid geben.', 'Absagen') : sure('Zeit löschen?', 'Das lässt sich nicht rückgängig machen.', 'Löschen'))) return false;
    await api('DELETE', plan ? `/appointments/${b.id}` : `/times/${b.id}`);
    toast('Entfernt.');
    return true;
  }
  return false;
}

const scale = 1.1; // pixels a minute
/** Puts what overlaps side by side. Returns how many lanes the busiest part has. */
function lanes(blocks) {
  const ends = [];
  for (const b of blocks) { let i = ends.findIndex((end) => end <= b.from); if (i < 0) i = ends.length; ends[i] = Math.max(b.to, b.from + 16 / scale); b.lane = i; }
  return Math.max(1, ends.length);
}

/** Moves a plan: to another time, another day, or to a colleague who then shows up below. For the mouse; the form does it for everybody else. */
function dragPlans(page, { found, first, users }) {
  page.addEventListener('pointerdown', (down) => {
    const block = down.target.closest('[data-move]');
    if (!block || down.button || down.pointerType === 'touch' || !matchMedia('(min-width: 701px)').matches) return;
    const [, b] = found(block.dataset.show), a = b.date, grip = down.clientY - block.getBoundingClientRect().top;
    let mark = null, people = null, target = null;
    const begin = () => {
      block.classList.add('tk-moving');
      document.body.classList.add('tk-dragging');
      mark = document.createElement('div');
      mark.className = 'tk-drop';
      if (can('plan')) {
        people = document.createElement('div');
        people.className = 'tk-droppeople';
        people.innerHTML = html`<span>Oder an</span>${users.filter((u) => u.active && u.id !== a.user_id).map((u) => html`<b data-person="${u.id}">${u.name}</b>`)}`;
        document.body.append(people);
      }
    };
    const move = (e) => {
      if (!mark) { if (Math.hypot(e.clientX - down.clientX, e.clientY - down.clientY) < 6) return; begin(); }
      e.preventDefault();
      if (e.clientY < 90) scrollBy(0, -12); else if (e.clientY > innerHeight - 40) scrollBy(0, 12);
      const under = document.elementsFromPoint(e.clientX, e.clientY), person = under.map((x) => x.closest('[data-person]')).find(Boolean), column = under.map((x) => x.closest('.tk-blocks')).find(Boolean);
      people?.querySelectorAll('[data-person]').forEach((x) => x.classList.toggle('tk-over', x === person));
      mark.remove();
      target = null;
      if (person) { target = { user_id: Number(person.dataset.person), day: a.day, start: a.start, name: person.textContent }; return; }
      if (!column) return;
      const at = Math.min(Math.max(0, Math.round((first + (e.clientY - grip - column.getBoundingClientRect().top) / scale) / 15) * 15), Math.floor((1439 - a.minutes) / 15) * 15);
      target = { user_id: a.user_id, day: column.dataset.date, start: clock(at) };
      mark.style.cssText = `top: ${((at - first) * scale).toFixed(1)}px; height: ${Math.max(16, a.minutes * scale - 2).toFixed(1)}px`;
      mark.textContent = `${clock(at)}–${clock(at + a.minutes)}`;
      column.append(mark);
    };
    const end = async (drop) => {
      removeEventListener('pointermove', move);
      removeEventListener('pointerup', up);
      removeEventListener('pointercancel', cancel);
      removeEventListener('keydown', key, true);
      if (!mark) return; // it was a click
      addEventListener('click', (e) => { e.stopPropagation(); e.preventDefault(); }, { capture: true, once: true });
      setTimeout(() => dispatchEvent(new Event('click')), 0); // no click follows if the mouse was let go elsewhere
      const to = target;
      const tidy = () => { mark.remove(); people?.remove(); block.classList.remove('tk-moving'); document.body.classList.remove('tk-dragging'); };
      people?.remove();
      if (!drop || !to || (to.user_id === a.user_id && to.day === a.day && to.start === a.start)) { tidy(); return; }
      const send = (force) => api('PUT', `/appointments/${a.id}`, { user_id: to.user_id, day: to.day, start: to.start, end: c.endOf(to.start, a.minutes), note: a.note, force });
      try {
        try { await send(false); } catch (error) {
          if (!error.fields?.overlap) throw error;
          if (!await window.pk95ui.confirm({ title: 'Das überschneidet sich', text: `${error.message}. Trotzdem verschieben?`, button: 'Trotzdem verschieben', tone: 'blue' })) { tidy(); return; }
          await send(true);
        }
        tidy();
        toast(`${to.name ? `An ${to.name} gegeben` : `Verschoben auf ${c.weekday(to.day).slice(0, 2)}, ${day(to.day).slice(0, 6)}, ${to.start} Uhr`}.${a.kind === 'work' ? '' : ' Sag dem Kunden Bescheid.'}`);
        reload();
      } catch (error) { tidy(); oops(error); }
    };
    const up = () => end(true), cancel = () => end(false), key = (e) => { if (e.key === 'Escape') { e.stopPropagation(); cancel(); } };
    addEventListener('pointermove', move);
    addEventListener('pointerup', up);
    addEventListener('pointercancel', cancel);
    addEventListener('keydown', key, true);
  });
}

export async function calendar(page, { query }) {
  const first = query.get('week') ? new Date(query.get('week') + 'T12:00') : new Date();
  first.setDate(first.getDate() - (first.getDay() + 6) % 7);
  const shift = (n) => { const d = new Date(first); d.setDate(d.getDate() + n); return c.isoDay(d); }, today = c.isoDay(new Date()), minute = new Date().getHours() * 60 + new Date().getMinutes();
  // everybody begins with the own week, who only dispatches with that of all
  const users = await api('GET', '/users'), self = String(state.user.id), who = query.get('user') || (can('work') || !can('plan') ? self : 'all'), all = who === 'all', mine = who === self, person = users.find((u) => String(u.id) === who) || state.user;
  const { days, away, set, plans } = await api('GET', '/workdays?' + new URLSearchParams({ from: shift(0), to: shift(6), user: who })), writes = mine && can('work', 'plan', 'judge');
  const link = (week, u = who) => '/calendar?' + new URLSearchParams({ ...(week ? { week } : {}), user: u });
  const shown = days.filter((d, i) => i < 5 || d.blocks.length || d.target), every = shown.flatMap((d) => d.blocks);
  const from = Math.floor(Math.min(480, ...every.map((b) => b.from), ...shown.filter((d) => d.shift.from).map((d) => Number(d.shift.from.slice(0, 2)) * 60)) / 60) * 60, to = Math.ceil(Math.max(1020, ...every.map((b) => b.to)) / 60) * 60;
  const sum = (k) => days.reduce((n, d) => n + d[k], 0), gaps = sum('gap'), late = every.filter((b) => b.open).length;
  // a plan that has its time, or needs none, is only a mark at the edge: the place belongs to what was done
  const settled = (d, b) => b.kind === 'plan' && !plans && !b.open && (b.recorded || d.day < today || (d.day === today && b.to <= minute));
  const place = (b, n = 1) => `--tk-top: ${((b.from - from) * scale).toFixed(1)}px; --tk-height: ${Math.max(16, (b.to - b.from) * scale - 2).toFixed(1)}px; --tk-lane: ${b.lane || 0}; --tk-lanes: ${n}`;
  const draw = (d, b, i, n) => {
    const id = `${d.day}:${i}`, time = html`<b class="tk-num">${span(b)}</b>`, missing = b.minutes < 30 ? '' : html`<small>${hours(b.minutes)} fehlen</small>`; // a short one has room for one line only
    if (b.kind === 'break') return html`<div class="tk-block tk-block--break" style="${place(b)}">${time} Pause</div>`;
    if (b.kind === 'gap') return writes ? html`<div class="tk-block tk-block--gap" style="${place(b)}"><button type="button" data-fill="${id}" aria-label="Lücke ${span(b)} füllen, ${hours(b.minutes)}${b.hints?.length ? `, Vorschlag: ${b.hints[0].title}` : ''}">${time}${missing}${b.hints?.length && b.minutes >= 45 ? html`<small class="tk-guess">War das ${b.hints[0].title}?</small>` : ''}</button><button type="button" class="pk-link" data-other="${id}" aria-label="${span(b)} ohne Ticket festhalten">Kein Ticket</button></div>` : html`<div class="tk-block tk-block--gap" style="${place(b)}">${time}${missing}</div>`;
    if (b.kind === 'other') { const inside = html`<span>${time} ${b.note}</span>`; return mine ? html`<button type="button" class="tk-block tk-block--other" data-change="${id}" style="${place(b, n)}">${inside}</button>` : html`<div class="tk-block tk-block--other" style="${place(b, n)}">${inside}</div>`; }
    if (settled(d, b)) return html`<span class="tk-planbar" style="${place(b)}" title="Geplant ${span(b)}: ${b.title}"></span>`; // the recorded time says it in words
    return html`<button type="button" class="tk-block ${b.kind === 'plan' ? b.open ? 'tk-block--open' : 'tk-block--plan' : ''}" data-show="${id}"${b.kind === 'plan' && !b.recorded && mayPlan(b.date) ? html` data-move title="Ziehen zum Verschieben"` : ''} style="${place(b, n)}"><span>${time} ${b.customer || b.title}</span>${all ? html`<small><b>${b.date.user}</b></small>` : ''}<small>${b.kind === 'plan' ? b.open ? 'Geplant, noch keine Zeit' : b.date.kind === 'work' ? 'Eingeplant' : 'Termin' : ''}${b.kind === 'plan' && b.customer ? ' · ' : ''}${b.customer ? b.title : ''}${b.kind === 'time' && b.note ? ` · ${b.note}` : ''}</small>
      ${b.planned ? html`<small>Geplant war ${b.planned}</small>` : ''}${b.kind === 'plan' && b.date.kind !== 'work' && !b.open ? html`<small data-drive="${b.id}" data-start="${b.date.start}" hidden></small>` : ''}</button>`;
  };
  const absent = (d) => away.filter((a) => a.from <= d && a.to >= d).map((a) => { const text = `${all ? `${a.user}: ` : ''}${c.nameIn(kinds, a.kind)}`; return can('plan') || a.user_id === state.user.id ? html`<button type="button" class="tk-away" data-away="${a.id}">${text}</button>` : html`<span class="tk-away">${text}</span>`; });
  const works = can('work', 'plan'), plan = can('plan');
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Einsatzplan</h1><p>${all ? 'Alle Kollegen' : mine ? 'Deine Woche' : person.name}</p></div><div class="pk-actions">
      ${plan ? html`<button type="button" class="pk-btn pk-btn--plain" data-everybody>${icon('clock')} Arbeitszeiten</button>` : ''}
      <details class="pk-menu"><summary class="pk-btn">${icon('plus')} Eintragen ${icon('chevron-down')}</summary><div class="pk-menu__box">${can('work', 'plan', 'judge') ? html`<button type="button" data-add="time">${icon('clock')} Gearbeitete Zeit</button>` : ''}${works ? html`<button type="button" data-add="plan">${icon('calendar')} Zeit einplanen</button>` : ''}${plan ? html`<button type="button" data-add="date">${icon('user')} Termin beim Kunden</button>` : ''}<button type="button" data-add="other">${icon('briefcase')} Zeit ohne Ticket</button><hr><button type="button" data-away="">${icon('sun')} Urlaub oder Abwesenheit</button></div></details></div></div>
    ${gaps || late ? html`<div class="pk-note pk-note--yellow"><div><b>${gaps ? `${hours(gaps)} fehlen in dieser Woche` : late === 1 ? 'Zu einem geplanten Eintrag fehlt die Zeit' : `Zu ${late} geplanten Einträgen fehlt die Zeit`}</b>${writes ? 'Klick auf etwas Gelbes. Wenn du in der Zeit in einem Ticket etwas gemacht hast, schlägt es dir die App vor. War es keine Arbeit an einem Ticket, wähle „Kein Ticket“.' : 'So viel Arbeitszeit ist noch nicht erklärt.'}</div></div>` : ''}
    ${!set && !plans ? html`<div class="pk-note"><div><b>Noch keine Arbeitszeiten eingetragen</b>${plan ? `Trag ein, wann ${mine ? 'du arbeitest' : `${person.name} arbeitet`}. Dann zeigt der Kalender auch die Lücken dazwischen.` : 'Die Disposition trägt sie ein. Dann zeigt der Kalender dir auch die Lücken dazwischen.'}</div>${plan ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-hours>Eintragen</button>` : ''}</div>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><nav class="tk-weeks" aria-label="Woche wählen">
          <a class="pk-btn pk-btn--plain" href="${link(shift(-7))}" data-step="ArrowLeft" title="Woche davor (Taste ←)" aria-label="Woche davor">${icon('back')}</a><b>${day(shift(0)).slice(0, 6)} – ${day(shift(6))}<small>KW ${weekNumber(first)}</small></b><a class="pk-btn pk-btn--plain" href="${link(shift(7))}" data-step="ArrowRight" title="Woche danach (Taste →)" aria-label="Woche danach">${icon('arrow-right')}</a>
          ${days.some((d) => d.day === today) ? '' : html`<a class="pk-btn pk-btn--plain" href="${link('')}">Heute</a>`}</nav><form class="pk-filters"><select class="pk-input" name="user" aria-label="Wessen Kalender">${c.options([[self, 'Meine Woche'], ['all', 'Alle Kollegen'], ...users.filter((u) => String(u.id) !== self && (u.active || String(u.id) === who)).map((u) => [u.id, u.name])], who)}</select></form>
        <div class="tk-weekfoot"><ul class="tk-legend" aria-label="Legende">${plans ? '' : html`<li class="tk-legend--time">Erfasst</li>`}<li class="tk-legend--plan">Geplant</li>${plans ? '' : html`<li class="tk-legend--gap">Fehlt</li>`}</ul>
        ${plans ? '' : html`<span class="pk-muted">${hours(sum('worked'))}${set ? ` von ${hours(sum('target'))}` : ''}</span>`}</div></div>
      <div class="tk-hoursweek" style="--tk-days: ${shown.length}; --tk-full: ${((to - from) * scale).toFixed(0)}px; --tk-least: ${all ? 170 : 120}px"><div class="tk-axis" aria-hidden="true">${[...Array((to - from) / 60 + 1)].map((_, i) => html`<span style="top: ${(i * 60 * scale).toFixed(0)}px">${clock(from + i * 60)}</span>`)}</div>
        ${shown.map((d) => { const n = lanes(d.blocks.filter((b) => b.kind === 'time' || b.kind === 'other' || (b.kind === 'plan' && !settled(d, b)))), names = absent(d.day); return html`<section class="${d.day === today ? 'tk-today' : ''}"><h3>${c.weekday(d.day)}<small>${day(d.day).slice(0, 6)}</small></h3><div class="tk-daysum">${names.length ? names : d.off || (d.target ? `${hours(d.worked)} von ${hours(d.target)}` : d.worked ? hours(d.worked) : set ? 'Frei' : '')}</div>
          <div class="tk-blocks" data-date="${d.day}">${d.blocks.map((b, i) => draw(d, b, i, n))}${d.day === today && minute > from && minute < to ? html`<i class="tk-now" style="top: ${((minute - from) * scale).toFixed(0)}px" aria-hidden="true"></i>` : ''}${d.blocks.length ? '' : html`<p class="pk-muted tk-nothing">Nichts eingetragen</p>`}</div></section>`; })}</div></section>`;
  fillDrives(page);
  page.querySelector('form').addEventListener('change', (e) => go(link(query.get('week') || '', e.target.value), true));
  const found = (key) => { const [date, i] = [key.slice(0, 10), Number(key.slice(11))]; return [date, days.find((d) => d.day === date).blocks[i]]; };
  dragPlans(page, { found, first: from, users });
  // an empty place in a day: from the quarter of an hour that was clicked, up to what comes next
  const empty = (el, y) => {
    const d = days.find((x) => x.day === el.dataset.date), start = Math.floor((from + (y - el.getBoundingClientRect().top) / scale) / 15) * 15, end = Math.min(start + 60, ...d.blocks.map((x) => x.from).filter((x) => x > start));
    if (d.day > today || (d.day === today && start >= minute)) return plan && all ? editAppointment({ date: d.day, start: clock(start) }) : planWork({ date: d.day, start: clock(start) });
    return recordTime({ preset: { day: d.day, start: clock(start), end: typed(end) } });
  };
  const add = { time: () => recordTime({}), plan: () => planWork({}), date: () => editAppointment({}), other: () => otherTime(today) };
  page.addEventListener('click', async (e) => {
    const blank = e.target.matches('.tk-blocks') && (writes || (all && plan)) && matchMedia('(min-width: 701px)').matches, b = blank ? e.target : e.target.closest('[data-show], [data-fill], [data-other], [data-change], [data-hours], [data-everybody], [data-add], [data-away]');
    if (!b) return;
    b.closest('details')?.removeAttribute('open');
    const x = b.dataset;
    try {
      const done = blank ? await empty(b, e.clientY) : 'hours' in x ? await editHours(person) : 'everybody' in x ? await allHours(users) : x.add ? await add[x.add]() : 'away' in x ? await editAbsence(users, away.find((a) => String(a.id) === x.away)) : x.show ? await show(...found(x.show), mine) : x.fill ? await fill(...found(x.fill)) : await otherTime(...found(x.other || x.change));
      if (done) reload();
    } catch (error) { oops(error); }
  });
}
