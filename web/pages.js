// Times, mailbox, billing, customers, services and material.
import * as c from './core.js';
import { recordTime, reload, go } from './tickets.js';
import { periods } from './contracts.js';
const { html, icon, api, state, isAdmin, can, field, input, area, select, check, dialog, toast, oops, hours, day, when } = c;

const head = (title, text, actions = '') => html`<div class="pk-pagehead"><div><h1>${title}</h1><p>${text}</p></div><div class="pk-actions">${actions}</div></div>`;
const act = (name, id, label, symbol, red) => html`<button type="button" class="pk-iconbtn ${red ? 'pk-iconbtn--red' : ''}" data-act="${name}" data-id="${id}" aria-label="${label}" data-pk-tip="${label}">${icon(symbol)}</button>`;
/** Runs the action of a clicked data-act button; a true answer draws the page anew. */
function onAct(page, actions) {
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b || b.disabled) return;
    b.disabled = true;
    try { if (await actions[b.dataset.act](b.dataset.id)) reload(); } catch (error) { oops(error); } finally { b.disabled = false; }
  });
}

// --- times ---

function period(name) {
  const now = new Date(), y = now.getFullYear(), m = now.getMonth(), monday = now.getDate() - (now.getDay() + 6) % 7;
  const range = { today: [now, now], week: [new Date(y, m, monday), new Date(y, m, monday + 6)], month: [new Date(y, m, 1), new Date(y, m + 1, 0)], last: [new Date(y, m - 1, 1), new Date(y, m, 0)] }[name];
  return range.map(c.isoDay);
}

export async function times(page, { query }) {
  const [users, customers] = await Promise.all([api('GET', '/users'), api('GET', '/customers')]);
  const [from, to] = period('week');
  const all = can('plan', 'judge', 'handover');
  const f = { from: query.get('from') || from, to: query.get('to') || to, user: query.get('user') ?? '', customer: query.get('customer') || '' };
  page.innerHTML = html`${head('Zeiten', all ? 'Alle Arbeitszeiten, über alle Tickets' : 'Deine Arbeitszeiten, über alle Tickets', html`<a class="pk-btn pk-btn--plain" href="/times/month">${icon('chart')} Monat</a><a class="pk-btn pk-btn--plain" href="/calendar">${icon('calendar')} Im Kalender</a><a class="pk-btn pk-btn--plain" data-csv href="" download>${icon('download')} Als CSV</a>${can('work', 'plan', 'judge') ? html`<button type="button" class="pk-btn" data-act="add">${icon('plus')} Zeit eintragen</button>` : ''}`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Zeitraum">${[['today', 'Heute'], ['week', 'Woche'], ['month', 'Monat'], ['last', 'Letzter Monat']].map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${period(v).join() === [f.from, f.to].join()}">${l}</button>`)}</div>
      <form class="pk-filters"><div style="width: 150px"><input class="pk-input" type="date" name="from" value="${f.from}" aria-label="Von"></div><div style="width: 150px"><input class="pk-input" type="date" name="to" value="${f.to}" aria-label="Bis"></div>
      ${all ? html`<select class="pk-input" name="user" aria-label="Techniker">${c.options([['', 'Alle Techniker'], ...users.map((u) => [u.id, u.name])], f.user)}</select>` : ''}<select class="pk-input" name="customer" aria-label="Kunde">${c.options([['', 'Alle Kunden'], ...customers.map((x) => [x.id, x.name])], f.customer)}</select></form></div><div data-list></div></section>`;
  const form = page.querySelector('form');
  let found = [], run = 0;
  const draw = async () => {
    const mine = ++run, params = new URLSearchParams(Object.entries(c.values(form)).filter(([, v]) => v));
    const list = await api('GET', '/times?' + params);
    if (mine !== run) return;
    page.querySelector('[data-csv]').href = '/api/times.csv?' + params;
    found = list;
    if (page.isConnected) history.replaceState(null, '', '/times?' + params);
    const days = [...new Set(found.map((x) => x.day))], sum = (l) => l.reduce((n, x) => n + x.minutes, 0);
    page.querySelector('[data-list]').innerHTML = found.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Zeit</th><th>Ticket</th><th>Leistung</th><th>Techniker</th><th class="pk-table__num">Dauer</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${days.map((d) => { const l = found.filter((x) => x.day === d); return html`<tr><td colspan="4"><b>${c.weekday(d)}, ${day(d)}</b></td><td class="pk-table__num" data-label="Summe"><b>${hours(sum(l))}</b></td><td></td></tr>${l.map((x) => html`<tr><td class="tk-num">${x.start}–${c.until(x)}${x.pause ? html`<small>${x.pause} Min. Pause</small>` : ''}</td>
        <td data-label="Ticket"><span><a href="/tickets/${x.ticket_id}">${x.ticket}</a><small>${x.number}${x.customer ? ` · ${x.customer}` : ''}</small></span></td><td data-label="Leistung"><span>${x.service}<small>${x.note}</small></span></td><td data-label="Techniker">${x.user}</td>
        <td class="pk-table__num" data-label="Dauer">${hours(x.minutes)}${x.charged ? '' : html`<small>nicht berechnet</small>`}</td><td class="pk-table__act">${x.locked || !(can('judge') || x.user_id === state.user.id) ? '' : html`${act('edit', x.id, 'Zeit bearbeiten', 'pencil')}${act('delete', x.id, 'Zeit löschen', 'trash', true)}`}</td></tr>`)}`; })}</tbody></table></div>
      <div class="pk-panel__foot"><span>${found.length === 1 ? 'Eine Zeit' : `${found.length} Zeiten`}</span><b>${hours(sum(found))}</b></div>` : c.empty('clock', 'Keine Zeiten in diesem Zeitraum', 'Wähle einen anderen Zeitraum oder trage eine Zeit ein.');
  };
  form.addEventListener('submit', (e) => e.preventDefault());
  const press = () => { const now = ['from', 'to'].map((k) => form.elements[k].value).join(); page.querySelectorAll('.pk-segments button').forEach((b) => b.setAttribute('aria-pressed', period(b.value).join() === now)); };
  form.addEventListener('change', () => { press(); draw().catch(oops); });
  page.querySelector('.pk-segments').addEventListener('click', (e) => {
    if (!e.target.value) return;
    [form.elements.from.value, form.elements.to.value] = period(e.target.value);
    press();
    draw().catch(oops);
  });
  const again = async (ok) => { if (ok) await draw(); };
  onAct(page, {
    add: async () => again(await recordTime({})),
    edit: async (id) => { const time = found.find((x) => String(x.id) === id); await again(await recordTime({ ticket: await api('GET', `/tickets/${time.ticket_id}`), time })); },
    delete: async (id) => { if (await window.pk95ui.confirm({ title: 'Zeit löschen?', text: 'Das lässt sich nicht rückgängig machen.', button: 'Löschen' })) { await api('DELETE', `/times/${id}`); toast('Gelöscht.'); await draw(); } },
  });
  await draw();
}

// --- mailbox ---

const mailBadge = (m) => m.state === 'ticket' ? html`<span class="pk-badge pk-badge--green">Ticket</span>` : m.state === 'ignored' ? html`<span class="pk-badge">Aussortiert</span>`
  : m.attempts ? html`<span class="pk-badge pk-badge--yellow">Neuer Versuch folgt</span>` : html`<span class="pk-badge pk-badge--blue pk-badge--busy">In Arbeit</span>`;

export async function inbox(page) {
  const d = await api('GET', '/mails'), on = state.settings.mail_on;
  page.innerHTML = html`${head('Postfach', on ? (d.fetched ? `Zuletzt abgerufen: ${when(d.fetched)}` : 'Noch nicht abgerufen') : 'Der Abruf ist ausgeschaltet', on ? html`<button type="button" class="pk-btn pk-btn--plain" data-act="fetch">${icon('refresh')} Jetzt abrufen</button>` : '')}
    ${d.error ? html`<div class="pk-note pk-note--red" role="alert"><div><b>Der letzte Abruf ist fehlgeschlagen</b>${d.error}</div></div>` : ''}
    ${on && !state.settings.ai_mail ? html`<div class="pk-note pk-note--yellow"><div><b>Die KI liest hier nicht mit</b>Aus jeder E-Mail wird ein Ticket mit dem Text der E-Mail.</div>${isAdmin() ? html`<a class="pk-btn pk-btn--plain pk-btn--small" href="/settings/ai">Einrichten</a>` : ''}</div>` : ''}
    <section class="pk-panel pk-panel--flush">${d.items.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>E-Mail</th><th>Absender</th><th>Empfangen</th><th>Ergebnis</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${d.items.map((m) => html`<tr><td><button type="button" class="pk-link" data-act="open" data-id="${m.id}">${m.subject || 'Ohne Betreff'}</button><small>${m.info}</small></td><td data-label="Absender"><span>${m.from_name || m.from_email}<small>${m.from_name ? m.from_email : ''}</small></span></td><td data-label="Empfangen" class="tk-num">${when(m.received)}</td>
        <td data-label="Ergebnis">${mailBadge(m)}</td><td class="pk-table__act">${m.ticket_id ? html`<a class="pk-link" href="/tickets/${m.ticket_id}">${m.number}</a>` : html`<button type="button" class="pk-link" data-act="ticket" data-id="${m.id}">Ticket anlegen</button>`}</td></tr>`)}</tbody></table></div>`
    : c.empty('mail', 'Noch keine E-Mails', on ? 'Neue E-Mails werden von selbst zu Tickets.' : 'Verbinde das Support-Postfach, dann werden neue E-Mails von selbst zu Tickets.', isAdmin() && !on ? html`<a class="pk-btn" href="/settings/mailbox">Postfach einrichten</a>` : '')}</section>`;
  onAct(page, {
    fetch: async () => { await api('POST', '/mails/fetch'); toast('Abgerufen.'); return true; },
    open: async (id) => { const m = await api('GET', `/mails/${id}`); await dialog({ title: m.subject || 'Ohne Betreff', wide: true, body: html`<p class="pk-muted pk-form__wide">${m.from_name} ${m.from_email}, ${when(m.received)}</p><p class="tk-text pk-form__wide">${m.text}</p>` }); },
    ticket: async (id) => { const r = await api('POST', `/mails/${id}/ticket`); toast('Ticket angelegt.'); go(`/tickets/${r.id}`); },
  });
}

// --- log of the AI ---

/** What one call was about: what went to the AI, and what came back. */
async function aiText(x, name) {
  const t = await api('GET', `/ai/log/${x.id}`);
  let answer = t.answer;
  try { answer = JSON.stringify(JSON.parse(t.answer.slice(t.answer.indexOf('{'), t.answer.lastIndexOf('}') + 1)), null, 2); } catch { /* plain text */ }
  const box = (title, text) => html`<section class="pk-form__wide"><h3 class="pk-label">${title}</h3><div class="tk-said tk-text">${text}</div></section>`;
  await dialog({
    title: name(x.task), wide: true,
    body: html`<p class="pk-muted pk-form__wide">${when(x.created)} · ${x.model}${x.number ? ` · ${x.number}` : ''}${x.result ? html`<br><b>${x.result}</b>` : ''}${x.error ? html`<br><b class="tk-bad">${x.error}</b>` : ''}</p>
      ${box(t.images ? `Das ging an die KI, dazu ${t.images === 1 ? 'ein Bild' : `${t.images} Bilder`}` : 'Das ging an die KI', t.question)}
      ${box('Das hat die KI geantwortet', answer || 'Es kam keine Antwort.')}
      <details class="pk-more pk-form__wide"><summary>${icon('chevron-down')}Anweisungen, die jedes Mal mitgehen</summary><div class="tk-said tk-text">${t.rules}</div></details>`,
  });
}

export async function aiLog(page, { query }) {
  const [from, to] = period('month'), f = { from: query.get('from') || from, to: query.get('to') || to, task: query.get('task') || '', ticket: query.get('ticket') || '' };
  const params = new URLSearchParams(Object.entries(f).filter(([, v]) => v)), d = await api('GET', '/ai/log?' + params);
  const total = (key) => d.sums.reduce((n, x) => n + x[key], 0), name = (id) => d.tasks.find((t) => t.id === id)?.name || id, count = (n) => n.toLocaleString('de-DE');
  const calls = total('calls'), unknown = total('unknown'), failed = total('failed');
  const stat = (symbol, value, label, small, tone = '') => html`<div class="pk-stat ${tone}">${icon(symbol)}<b>${value}</b><span>${label}<small>${small}</small></span></div>`;
  page.innerHTML = html`${head('KI-Protokoll', 'Wofür die KI benutzt wurde und was es gekostet hat', html`<a class="pk-btn pk-btn--plain" href="/settings/ai">${icon('cog')} Einstellungen</a><a class="pk-btn pk-btn--plain" href="/api/ai/log.csv?${params}" download>${icon('download')} Als CSV</a>`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Zeitraum">${[['today', 'Heute'], ['week', 'Woche'], ['month', 'Monat'], ['last', 'Letzter Monat']].map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${period(v).join() === [f.from, f.to].join()}">${l}</button>`)}</div>
      <form class="pk-filters"><div style="width: 150px"><input class="pk-input" type="date" name="from" value="${f.from}" aria-label="Von"></div><div style="width: 150px"><input class="pk-input" type="date" name="to" value="${f.to}" aria-label="Bis"></div><select class="pk-input" name="task" aria-label="Funktion">${c.options([['', 'Alle Funktionen'], ...d.tasks.map((t) => [t.id, t.name])], f.task)}</select></form></div></section>
    <div class="pk-stats"><section><h2>${day(f.from)} bis ${day(f.to)}</h2><div>${stat('euro', c.cost(total('cost')), 'Kosten', 'netto')}${stat('sparkles', count(calls), calls === 1 ? 'Aufruf' : 'Aufrufe', `${count(total('input') + total('output'))} Tokens`)}${stat('warn', count(failed), 'Fehler', 'ohne Antwort', failed ? 'pk-stat--yellow' : '')}</div></section></div>
    ${f.ticket ? html`<div class="pk-note"><div>Nur die Aufrufe zu <a class="pk-link" href="/tickets/${f.ticket}">${d.number || 'diesem Ticket'}</a>.</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/ai">Alle zeigen</a></div>` : ''}
    ${unknown ? html`<div class="pk-note pk-note--yellow"><div><b>Bei ${unknown === 1 ? 'einem Aufruf' : `${unknown} Aufrufen`} sind die Kosten unbekannt</b>Entweder fehlt der Preis des Modells in den Einstellungen, oder die Verbindung brach vor der Antwort ab. In der Summe sind sie nicht enthalten.</div></div>` : ''}
    ${d.sums.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Wofür</h2></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Funktion</th><th class="pk-table__num">Aufrufe</th><th class="pk-table__num">Eingabe</th><th class="pk-table__num">Ausgabe</th><th class="pk-table__num">Im Schnitt</th><th class="pk-table__num">Kosten</th></tr></thead><tbody>
      ${d.sums.map((x) => html`<tr><td><b>${name(x.task)}</b><small>${x.model}</small></td><td data-label="Aufrufe" class="pk-table__num">${count(x.calls)}</td><td data-label="Eingabe" class="pk-table__num">${count(x.input)}<small>${x.cached ? `${count(x.cached)} aus dem Cache` : ''}</small></td><td data-label="Ausgabe" class="pk-table__num">${count(x.output)}</td><td data-label="Im Schnitt" class="pk-table__num">${x.calls > x.unknown ? c.cost(x.cost / (x.calls - x.unknown)) : '–'}</td><td data-label="Kosten" class="pk-table__num"><b>${x.calls > x.unknown ? c.cost(x.cost) : 'unbekannt'}</b></td></tr>`)}</tbody></table></div></section>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Jeder Aufruf</h2></div>${d.items.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Zeit</th><th>Funktion</th><th>Für</th><th>Wer</th><th class="pk-table__num">Tokens</th><th class="pk-table__num">Dauer</th><th class="pk-table__num">Kosten</th><th><span class="pk-sr">Ansehen</span></th></tr></thead><tbody>
      ${d.items.map((x) => html`<tr><td class="tk-num">${when(x.created)}</td><td data-label="Funktion"><span>${name(x.task)}<small>${x.model}</small>${x.result ? html`<small class="tk-result">${x.result}</small>` : ''}${x.error ? html`<small class="tk-bad">${x.error}</small>` : ''}</span></td><td data-label="Für"><span>${x.ticket_id ? html`<a class="pk-link" href="/tickets/${x.ticket_id}">${x.number}</a>` : ''}<small>${x.subject}</small>${x.ticket_id || x.subject ? '' : '–'}</span></td><td data-label="Wer">${x.user || 'Automatisch'}</td>
        <td data-label="Tokens" class="pk-table__num">${count(x.input)} + ${count(x.output)}</td><td data-label="Dauer" class="pk-table__num">${(x.duration / 1000).toLocaleString('de-DE', { maximumFractionDigits: 1 })} s</td><td data-label="Kosten" class="pk-table__num">${x.cost === null ? 'unbekannt' : c.cost(x.cost)}</td><td class="pk-table__act">${x.has_text ? act('text', x.id, 'Frage und Antwort ansehen', 'eye') : ''}</td></tr>`)}</tbody></table></div>
      ${calls > d.items.length ? html`<div class="pk-panel__foot"><span>Die letzten ${d.items.length} von ${count(calls)}. Alle stehen in der CSV-Datei.</span></div>` : ''}` : c.empty('sparkles', 'Keine Aufrufe in diesem Zeitraum', 'Sobald die KI etwas liest oder schreibt, steht es hier.')}</section>
    <p class="pk-help">Tokens sind Eingabe + Ausgabe. Die Kosten sind aus den Preisen in den Einstellungen berechnet, netto. Hetzner rundet auf der Rechnung je Monat, Modell und Token-Art auf volle Cent auf, sie fällt deshalb etwas höher aus. Frage und Antwort öffnest du mit dem Auge. Sie werden nach der Zeit gelöscht, die in den Einstellungen steht, und mit ihrem Ticket.</p>`;
  onAct(page, { text: (id) => aiText(d.items.find((x) => String(x.id) === id), name) });
  const form = page.querySelector('form'), show = (v) => go('/ai?' + new URLSearchParams(Object.entries(v).filter(([, x]) => x)), true);
  form.addEventListener('submit', (e) => e.preventDefault());
  form.addEventListener('change', () => show({ ...c.values(form), ticket: f.ticket }));
  page.querySelector('.pk-segments').addEventListener('click', (e) => { if (e.target.value) { const [a, b] = period(e.target.value); show({ from: a, to: b, task: f.task, ticket: f.ticket }); } });
}

// --- customers ---

/** Hours until somebody reacts, one field per priority. */
export const slaFields = (minutes) => c.priorities.slice().reverse().map(([p, name]) => field(name, input(`sla:${p}`, c.plainHours(minutes[p]), { inputmode: 'decimal', placeholder: 'keine' })));
export const slaValues = (f) => Object.fromEntries(c.priorities.map(([p]) => [p, c.minutesOf(f[`sla:${p}`], `sla:${p}`)]));

/** Who of a customer may sign in to the portal. */
export async function portalAccess(x) {
  const smtp = state.settings.smtp_on;
  const draw = async (el) => {
    const list = await api('GET', `/customers/${x.id}/contacts`), box = el.querySelector('[data-list]');
    const status = (k) => !k.active ? html`<span class="pk-badge">Gesperrt</span>` : k.ready ? html`<span class="pk-badge pk-badge--green">Aktiv</span>` : k.invited * 1000 > Date.now() ? html`<span class="pk-badge pk-badge--blue">Eingeladen</span>` : html`<span class="pk-badge pk-badge--yellow">Noch nicht eingeladen</span>`;
    box.innerHTML = list.length ? html`${list.map((k) => html`<div class="tk-service"><div class="tk-service__head"><div><b>${k.name}</b> ${status(k)}<small>${k.email} · ${k.all_tickets ? 'sieht alle Tickets des Kunden' : 'sieht nur eigene Tickets'}${k.seen ? ` · zuletzt da ${when(k.seen)}` : ''}</small></div><div class="pk-actions">${act('edit', k.id, `${k.name} bearbeiten`, 'pencil')}${act('drop', k.id, `${k.name} entfernen`, 'trash', true)}</div></div>
      ${k.active && state.settings.portal_on ? html`<div class="pk-actions tk-fill">${smtp ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="mail" data-id="${k.id}">${icon('mail')} ${k.ready ? 'Neues Passwort mailen' : 'Einladung mailen'}</button>` : ''}<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="link" data-id="${k.id}">${icon('link')} Link anzeigen</button></div>` : ''}</div>`)}` : c.empty('user', 'Noch niemand', 'Lege fest, wer sich im Portal anmelden darf.');
    return list;
  };
  const edit = (k) => dialog({
    title: k ? k.name : 'Neuer Zugang', button: k ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', k?.name || (k ? '' : x.contact), { required: true }), { required: true })}${field('E-Mail-Adresse', input('email', k?.email || (k ? '' : x.email), { type: 'email', required: true }), { required: true, help: k ? 'Mit einer anderen Adresse braucht die Person eine neue Einladung.' : '' })}${field('Telefon', input('phone', k?.phone || '', { type: 'tel' }), { wide: true })}
      ${check('all_tickets', 'Sieht alle Tickets des Kunden', k ? k.all_tickets : false, 'Sonst nur die, in denen ihre E-Mail-Adresse steht.')}${k ? check('active', 'Aktiv', k.active, 'Ohne Häkchen wird die Person sofort abgemeldet.') : ''}`,
    save: async (f) => { await api(k ? 'PUT' : 'POST', k ? `/contacts/${k.id}` : `/customers/${x.id}/contacts`, f); toast('Gespeichert.'); },
  });
  await dialog({
    title: `Kundenportal: ${x.name}`, wide: true,
    body: html`<div class="pk-form__wide pk-stack">${state.settings.portal_on ? '' : html`<div class="pk-note pk-note--yellow"><div><b>Das Portal ist noch ausgeschaltet</b>${isAdmin() ? 'Erst danach kannst du jemanden einladen.' : 'Ein Administrator kann es in den Einstellungen einschalten.'}</div>${isAdmin() ? html`<a class="pk-btn pk-btn--plain pk-btn--small" href="/settings/portal" target="_blank" rel="noopener">Einstellungen</a>` : ''}</div>`}<div data-link></div><div data-list></div><div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="edit">${icon('plus')} Neuer Zugang</button></div></div>`,
    ready: async (el) => {
      let list = [];
      try { list = await draw(el); } catch (error) { oops(error); }
      el.addEventListener('click', async (e) => {
        const b = e.target.closest('[data-act]'), k = list.find((one) => String(one.id) === b?.dataset.id), shown = el.querySelector('[data-link]');
        if (!b) return;
        b.disabled = true;
        try {
          if (b.dataset.act === 'edit') await edit(k);
          if (b.dataset.act === 'drop' && await window.pk95ui.confirm({ title: 'Zugang entfernen?', text: `${k.name} kann sich dann nicht mehr anmelden. Die Tickets bleiben.`, button: 'Entfernen' })) await api('DELETE', `/contacts/${k.id}`);
          if (b.dataset.act === 'mail' && await window.pk95ui.confirm({ title: 'E-Mail schicken?', text: `${k.name} bekommt an ${k.email} einen Link, um ein Passwort festzulegen.`, button: 'Schicken', tone: 'blue' })) { await api('POST', `/contacts/${k.id}/invite`, { mail: true }); toast('Einladung verschickt.'); }
          if (b.dataset.act === 'link') { const r = await api('POST', `/contacts/${k.id}/invite`, { mail: false }); shown.innerHTML = html`<div class="pk-note pk-note--green"><div><b>Link für ${k.name}</b>Gilt bis ${when(r.until)} und nur einmal. Er wird nur jetzt gezeigt.<br><span class="pk-mono pk-break--any">${r.link}</span></div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-pk-copy="${r.link}">Kopieren</button></div>`; shown.scrollIntoView({ block: 'nearest' }); }
          list = await draw(el);
        } catch (error) { oops(error); } finally { b.disabled = false; }
      });
    },
  });
}

/** Resolves to true, for a new one to its id and name. */
export async function editCustomer(x, preset = {}) {
  const v = x || preset;
  return dialog({
    title: x ? x.name : 'Neuer Kunde', wide: true, button: x ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', v.name, { required: true }), { required: true })}${field('Kundennummer', input('number', v.number))}
      ${field('Ansprechpartner', input('contact', v.contact))}${field('Telefon', input('phone', v.phone, { type: 'tel' }))}${field('E-Mail', input('email', v.email, { type: 'email' }))}${field('Straße', input('street', v.street))}
      ${field('PLZ', input('zip', v.zip))}${field('Ort', input('city', v.city))}${check('no_map', 'Privatkunde: Adresse nicht an den Kartendienst geben', v.no_map, 'Der Fahrweg erscheint dann nicht. Der Kartendienst erlaubt keine personenbezogenen Daten.')}
      ${field('Absender im Postfach', input('mail_match', v.mail_match, { placeholder: 'example.com, chef@example.org' }), { wide: true, help: 'Domains und weitere Adressen, durch Komma getrennt. E-Mails von dort gehören zu diesem Kunden. Keine Domain eintragen, die viele nutzen, etwa gmail.com.' })}
      ${field('Abrechnungstakt', select('interval', [['0', 'Wie allgemein'], ...c.intervals], v.interval || 0))}${field('Zusammenfassen', select('grouping', [['', 'Wie allgemein'], ...c.groupings], v.grouping))}
      <fieldset class="pk-group pk-form__wide"><legend>Vertrag</legend><div class="pk-form">${field('Stundenkontingent', input('quota', c.plainHours(v.quota), { inputmode: 'decimal', placeholder: 'Stunden, zum Beispiel 10' }), { help: 'Leer lassen, wenn keins vereinbart ist.' })}${field('Gilt', select('quota_period', periods, v.quota_period || 'month'))}
        ${check('sla_own', 'Eigene Reaktionszeiten', !!v.sla, state.settings.sla_on ? 'Sonst gelten die allgemeinen aus den Einstellungen.' : 'Reaktionszeiten sind noch ausgeschaltet. Ein Administrator schaltet sie in den Einstellungen ein.')}<div class="pk-form pk-form__wide" data-sla${v.sla ? '' : html` hidden`}>${slaFields(v.sla?.minutes || {})}${check('sla_always', 'Rund um die Uhr', v.sla?.always, 'Die Zeit läuft auch nachts und am Wochenende.')}</div></div></fieldset>
      ${field('Notiz', area('note', v.note, { rows: 3 }), { wide: true, help: 'Nur für euch, steht an jedem Ticket des Kunden.' })}
      ${x && isAdmin() ? html`<fieldset class="pk-group pk-form__wide"><legend>PK95 Monitoring</legend><p class="pk-help">${x.alerts ? 'Störungen bei diesem Kunden werden von selbst zu Tickets.' : 'Lass Störungen aus dem PK95 Monitoring dieses Kunden von selbst zu Tickets werden.'}</p><div class="pk-actions" style="margin-top: 8px"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-token>${x.alerts ? 'Neuen Zugang erstellen' : 'Zugang erstellen'}</button>${x.alerts ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-token-off>Zugang entfernen</button>` : ''}</div><div data-token-shown></div></fieldset>` : ''}${x ? check('archived', 'Archiviert', v.archived, 'Steht bei neuen Tickets nicht mehr zur Wahl.') : ''}`,
    ready: (el) => {
      el.querySelector('[name=sla_own]').addEventListener('change', (e) => { el.querySelector('[data-sla]').hidden = !e.target.checked; });
      const shown = el.querySelector('[data-token-shown]');
      el.querySelector('[data-token]')?.addEventListener('click', async () => {
        if (x.alerts && !await window.pk95ui.confirm({ title: 'Neuen Zugang erstellen?', text: 'Der bisherige gilt dann sofort nicht mehr.', button: 'Erstellen', tone: 'blue' })) return;
        try {
          const { token } = await api('POST', `/customers/${x.id}/alert-token`);
          x.alerts = true;
          shown.innerHTML = html`<div class="pk-note pk-note--green" style="margin-top: 12px"><div><b>In PK95 Monitoring eintragen</b>Einstellungen, Benachrichtigungen, Webhook, Art JSON. Das Token wird nur jetzt gezeigt.<dl class="pk-note__list"><dt>Adresse</dt><dd>${location.origin}/api/alerts</dd><dt>Token</dt><dd>${token}</dd></dl></div></div>`;
        } catch (error) { oops(error); }
      });
      el.querySelector('[data-token-off]')?.addEventListener('click', async () => { try { await api('DELETE', `/customers/${x.id}/alert-token`); x.alerts = false; shown.innerHTML = html`<p class="pk-help">Der Zugang ist entfernt.</p>`; } catch (error) { oops(error); } });
    },
    save: async (f) => { const body = { ...v, ...f, interval: Number(f.interval), quota: c.minutesOf(f.quota, 'quota'), sla: f.sla_own ? { minutes: slaValues(f), always: f.sla_always } : null }; const made = await api(x ? 'PUT' : 'POST', x ? `/customers/${x.id}` : '/customers', body); toast(x ? 'Gespeichert.' : 'Kunde angelegt.'); return x ? true : { id: made.id, name: f.name }; },
  });
}

/** A list with search over what it shows, for lists that are loaded as a whole. */
const searchable = (page) => page.querySelector('[data-search]')?.addEventListener('input', (e) => {
  const words = e.target.value.toLowerCase().split(/\s+/);
  page.querySelectorAll('tbody tr').forEach((row) => { row.hidden = !words.every((w) => row.textContent.toLowerCase().includes(w)); });
});
const searchBox = (text) => html`<label class="pk-search">${icon('search')}<span class="pk-sr">Suchen</span><input class="pk-input" type="search" data-search placeholder="${text}"></label>`;

export async function customers(page) {
  const list = await api('GET', '/customers');
  page.innerHTML = html`${head('Kunden', list.length === 1 ? 'Ein Kunde' : `${list.length} Kunden`, can('catalog') ? html`<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neuer Kunde</button>` : '')}
    <section class="pk-panel pk-panel--flush">${list.length ? html`<div class="pk-panel__head">${searchBox('Name, Nummer, Ort')}</div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Kunde</th><th>Kontakt</th><th>Ort</th><th>Takt</th><th>Offen</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((x) => html`<tr class="${x.archived ? 'pk-table__off' : ''}"><td><a href="/customers/${x.id}">${x.name}</a><small>${x.number}${x.archived ? ' archiviert' : ''}</small></td><td data-label="Kontakt"><span>${x.contact}<small>${x.phone}</small></span></td><td data-label="Ort">${x.city}</td>
        <td data-label="Takt"><span>${x.interval ? c.nameIn(c.intervals, x.interval) : html`<span class="pk-muted">Wie allgemein</span>`}<small>${x.grouping ? c.nameIn(c.groupings, x.grouping) : ''}</small></span></td><td data-label="Offen">${x.open ? html`<a class="pk-link" href="/customers/${x.id}">${x.open === 1 ? 'Ein Ticket' : `${x.open} Tickets`}</a>` : html`<span class="pk-muted">–</span>`}</td>
        <td class="pk-table__act">${can('catalog') ? html`${act('portal', x.id, `Kundenportal für ${x.name}`, 'key')}${act('edit', x.id, `${x.name} bearbeiten`, 'pencil')}` : ''}</td></tr>`)}</tbody></table></div>` : c.empty('user', 'Noch keine Kunden', 'Lege den ersten Kunden an.')}</section>`;
  searchable(page);
  onAct(page, { edit: (id) => editCustomer(list.find((x) => String(x.id) === id)), portal: (id) => portalAccess(list.find((x) => String(x.id) === id)) });
}

// --- services ---

async function editService(x) {
  return dialog({
    title: x ? x.name : 'Neue Leistung', button: x ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', x?.name, { required: true, placeholder: 'Zum Beispiel Fernwartung' }), { required: true, wide: true })}
      ${field('Art', select('unit', [['hour', 'Nach Zeit'], ['flat', 'Pauschale']], x?.unit || 'hour'))}
      ${field('Abrechnungstakt', select('interval', [['0', 'Wie allgemein'], ...c.intervals], x?.interval || 0), { wide: true, help: 'Gilt nur für Leistungen nach Zeit. Hat der Kunde einen eigenen Takt, gilt seiner.' })}${x ? check('archived', 'Archiviert', x.archived, 'Steht in Tickets nicht mehr zur Wahl.') : ''}
      ${x ? html`<p class="pk-help pk-form__wide">Leistungen, die schon in Tickets stehen, behalten ihren Takt.</p>` : ''}`,
    save: async (f) => { await api(x ? 'PUT' : 'POST', x ? `/services/${x.id}` : '/services', { ...x, ...f, interval: Number(f.interval) }); toast('Gespeichert.'); },
  });
}

export async function services(page) {
  const list = await api('GET', '/services');
  page.innerHTML = html`${head('Leistungen', 'Was ihr macht, nach Zeit oder als Pauschale', can('catalog') ? html`<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neue Leistung</button>` : '')}
    <section class="pk-panel pk-panel--flush">${list.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Leistung</th><th>Art</th><th>Takt</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((x) => html`<tr class="${x.archived ? 'pk-table__off' : ''}"><td><b>${x.name}</b>${x.archived ? html`<small>archiviert</small>` : ''}</td><td data-label="Art">${x.unit === 'hour' ? 'Nach Zeit' : 'Pauschale'}</td><td data-label="Takt">${x.unit === 'flat' ? '–' : x.interval ? c.nameIn(c.intervals, x.interval) : html`<span class="pk-muted">Wie allgemein</span>`}</td>
        <td class="pk-table__act">${can('catalog') ? act('edit', x.id, `${x.name} bearbeiten`, 'pencil') : ''}</td></tr>`)}</tbody></table></div>` : c.empty('briefcase', 'Noch keine Leistungen', 'Zum Beispiel Fernwartung, Techniker vor Ort und Anfahrt. Ohne Leistung lässt sich keine Zeit eintragen.')}</section>`;
  onAct(page, { edit: (id) => editService(list.find((x) => String(x.id) === id)) });
}

// --- material ---

async function editArticle(x) {
  return dialog({
    title: x ? x.name : 'Neuer Artikel', button: x ? 'Speichern' : 'Anlegen',
    body: html`${field('Bezeichnung', input('name', x?.name, { required: true }), { required: true, wide: true })}${field('Artikelnummer', input('number', x?.number))}${field('Einheit', input('unit', x?.unit || 'Stk.', { required: true }), { required: true })}
      ${x ? check('archived', 'Archiviert', x.archived, 'Steht in Tickets nicht mehr zur Wahl.') : ''}`,
    save: async (f) => { await api(x ? 'PUT' : 'POST', x ? `/materials/${x.id}` : '/materials', { ...x, ...f }); toast('Gespeichert.'); },
  });
}
const importArticles = () => dialog({
  title: 'Artikel importieren', button: 'Importieren',
  body: html`${field('CSV-Datei', input('file', '', { type: 'file', accept: '.csv,.txt', required: true }), { required: true, wide: true })}<div class="pk-help pk-form__wide">Die erste Zeile nennt die Spalten: <b>Bezeichnung</b>, auf Wunsch <b>Artikelnummer</b> und <b>Einheit</b>. Andere Spalten, auch Preise, werden nicht übernommen. Artikel mit bekannter Nummer werden aktualisiert.</div>`,
  save: async (_, el) => {
    const body = new FormData();
    body.append('file', el.querySelector('[name=file]').files[0]);
    const r = await api('POST', '/materials/import', body);
    toast(`${r.added} neu, ${r.updated} aktualisiert.`);
  },
});

export async function materials(page) {
  page.innerHTML = html`${head('Material', html`<span data-count></span>`, html`${can('catalog') ? html`<button type="button" class="pk-btn pk-btn--plain" data-act="import">${icon('upload')} CSV importieren</button>` : ''}<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neuer Artikel</button>`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head">${searchBox('Nummer oder Bezeichnung')}<label class="pk-check"><input type="checkbox" data-archived><span>Auch archivierte</span></label></div><div data-list></div></section>`;
  let items = [], run = 0;
  const q = page.querySelector('[data-search]'), archived = page.querySelector('[data-archived]');
  const draw = async () => {
    const mine = ++run, d = await api('GET', '/materials?' + new URLSearchParams({ q: q.value, archived: archived.checked ? '1' : '' }));
    if (mine !== run) return;
    items = d.items;
    page.querySelector('[data-count]').textContent = d.total === 1 ? 'Ein Artikel' : `${d.total.toLocaleString('de-DE')} Artikel`;
    page.querySelector('[data-list]').innerHTML = items.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Artikel</th><th>Nummer</th><th>Einheit</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${items.map((x) => html`<tr class="${x.archived ? 'pk-table__off' : ''}"><td><b>${x.name}</b>${x.archived ? html`<small>archiviert</small>` : ''}</td><td data-label="Nummer" class="pk-mono">${x.number || '–'}</td><td data-label="Einheit">${x.unit}</td><td class="pk-table__act">${act('edit', x.id, `${x.name} bearbeiten`, 'pencil')}</td></tr>`)}</tbody></table></div>
      ${d.total > items.length ? html`<div class="pk-panel__foot"><span>Die ersten ${items.length} von ${d.total.toLocaleString('de-DE')}. Suche nach dem, was fehlt.</span></div>` : ''}` : c.empty('box', 'Kein Artikel gefunden', 'Lege Artikel einzeln an oder importiere eine Liste als CSV-Datei.');
  };
  q.addEventListener('input', c.later(() => draw().catch(oops)));
  archived.addEventListener('change', () => draw().catch(oops));
  onAct(page, { edit: (id) => editArticle(items.find((x) => String(x.id) === id)), import: importArticles });
  await draw();
}
