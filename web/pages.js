// Times, mailbox, billing, customers, services and material.
import * as c from './core.js';
import { recordTime, reload, go, billTable } from './tickets.js';
const { html, icon, api, state, isAdmin, field, input, area, select, check, dialog, toast, oops, hours, day, when } = c;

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
  const f = { from: query.get('from') || from, to: query.get('to') || to, user: query.get('user') ?? '', customer: query.get('customer') || '' };
  page.innerHTML = html`${head('Zeiten', 'Alle Arbeitszeiten, über alle Tickets', html`<a class="pk-btn pk-btn--plain" data-csv href="" download>${icon('download')} Als CSV</a><button type="button" class="pk-btn" data-act="add">${icon('plus')} Zeit eintragen</button>`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Zeitraum">${[['today', 'Heute'], ['week', 'Woche'], ['month', 'Monat'], ['last', 'Letzter Monat']].map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${period(v).join() === [f.from, f.to].join()}">${l}</button>`)}</div>
      <form class="pk-filters"><div style="width: 150px"><input class="pk-input" type="date" name="from" value="${f.from}" aria-label="Von"></div><div style="width: 150px"><input class="pk-input" type="date" name="to" value="${f.to}" aria-label="Bis"></div>
      <select class="pk-input" name="user" aria-label="Techniker">${c.options([['', 'Alle Techniker'], ...users.map((u) => [u.id, u.name])], f.user)}</select><select class="pk-input" name="customer" aria-label="Kunde">${c.options([['', 'Alle Kunden'], ...customers.map((x) => [x.id, x.name])], f.customer)}</select></form></div><div data-list></div></section>`;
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
      ${days.map((d) => { const l = found.filter((x) => x.day === d); return html`<tr><td colspan="4"><b>${c.weekday(d)}, ${day(d)}</b></td><td class="pk-table__num" data-label="Summe"><b>${hours(sum(l))}</b></td><td></td></tr>${l.map((x) => html`<tr><td class="tk-num">${x.start}–${c.endOf(x.start, x.minutes)}</td>
        <td data-label="Ticket"><span><a href="/tickets/${x.ticket_id}">${x.ticket}</a><small>${x.number}${x.customer ? ` · ${x.customer}` : ''}</small></span></td><td data-label="Leistung"><span>${x.service}<small>${x.note}</small></span></td><td data-label="Techniker">${x.user}</td>
        <td class="pk-table__num" data-label="Dauer">${hours(x.minutes)}${x.charged ? '' : html`<small>nicht berechnet</small>`}</td><td class="pk-table__act">${x.locked || !(isAdmin() || x.user_id === state.user.id) ? '' : html`${act('edit', x.id, 'Zeit bearbeiten', 'pencil')}${act('delete', x.id, 'Zeit löschen', 'trash', true)}`}</td></tr>`)}`; })}</tbody></table></div>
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

// --- billing ---

export async function billing(page, { query }) {
  const billed = query.get('state') === 'billed', customer = query.get('customer') || '';
  const params = new URLSearchParams({ ...(billed ? { state: 'billed' } : {}), ...(customer ? { customer } : {}) });
  const [list, customers] = await Promise.all([api('GET', '/billing?' + params), api('GET', '/customers')]);
  const total = (l) => l.reduce((n, t) => n + t.bill.billed, 0);
  page.innerHTML = html`${head('Übergabe', billed ? 'Diese Tickets stehen schon im Abrechnungssystem' : 'Erledigte Tickets, die noch ins Abrechnungssystem müssen', html`<a class="pk-btn pk-btn--plain" href="/api/billing.csv?${params}" download>${icon('download')} Als CSV</a>${billed || !list.length ? '' : html`<button type="button" class="pk-btn" data-act="bill">${icon('check')} Als übergeben markieren</button>`}`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Stand"><button type="button" value="" aria-pressed="${!billed}">Offen</button><button type="button" value="billed" aria-pressed="${billed}">Übergeben</button></div>
      <form class="pk-filters"><select class="pk-input" name="customer" aria-label="Kunde">${c.options([['', 'Alle Kunden'], ...customers.map((x) => [x.id, x.name])], customer)}</select></form></div>
      ${list.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr>${billed ? '' : html`<th><label class="pk-check"><input type="checkbox" data-all checked><span class="pk-sr">Alle auswählen</span></label></th>`}<th>Ticket</th><th>Kunde</th><th>${billed ? 'Übergeben' : 'Erledigt'}</th><th>Bericht</th><th class="pk-table__num">Gearbeitet</th><th class="pk-table__num">Berechnet</th></tr></thead><tbody>
        ${list.map((t) => html`<tr>${billed ? '' : html`<td><label class="pk-check"><input type="checkbox" data-pick="${t.id}" checked><span class="pk-sr">${t.number} auswählen</span></label></td>`}<td><a href="/tickets/${t.id}">${t.title}</a><small>${t.number}</small></td><td data-label="Kunde">${t.customer || html`<span class="pk-badge pk-badge--yellow">Nicht zugeordnet</span>`}</td>
          <td data-label="${billed ? 'Übergeben' : 'Erledigt'}">${when(billed ? t.billed : t.done).split(',')[0]}</td><td data-label="Bericht">${t.signed ? html`<span class="pk-badge pk-badge--green">Unterschrieben</span>` : html`<span class="pk-muted">–</span>`}</td><td data-label="Gearbeitet" class="pk-table__num">${hours(t.bill.worked)}</td><td data-label="Berechnet" class="pk-table__num"><button type="button" class="pk-link" data-act="lines" data-id="${t.id}" aria-label="Posten von ${t.number}">${hours(t.bill.billed)}</button></td></tr>`)}</tbody></table></div><div class="pk-panel__foot"><span data-picked></span><b data-total></b></div>`
    : c.empty('upload', billed ? 'Noch nichts übergeben' : 'Nichts zu übergeben', billed ? 'Übergebene Tickets stehen hier.' : 'Sobald ein Ticket erledigt ist, steht es hier.')}</section>`;
  const picked = () => billed ? list : list.filter((t) => page.querySelector(`[data-pick="${t.id}"]`).checked);
  const sum = () => {
    if (!list.length) return;
    const l = picked(), all = page.querySelector('[data-all]');
    page.querySelector('[data-picked]').textContent = l.length === 1 ? 'Ein Ticket' : `${l.length} Tickets`;
    page.querySelector('[data-total]').textContent = `${hours(total(l))} berechnet`;
    if (all) { all.checked = l.length === list.length; all.indeterminate = l.length > 0 && l.length < list.length; }
    const b = page.querySelector('[data-act=bill]');
    if (b) b.disabled = !l.length;
  };
  sum();
  const show = (s, cu) => go('/billing?' + new URLSearchParams({ ...(s ? { state: s } : {}), ...(cu ? { customer: cu } : {}) }), true);
  page.addEventListener('change', (e) => {
    if (e.target.name === 'customer') { show(billed ? 'billed' : '', e.target.value); return; }
    if ('all' in e.target.dataset) page.querySelectorAll('[data-pick]').forEach((x) => { x.checked = e.target.checked; });
    sum();
  });
  page.querySelector('.pk-segments').addEventListener('click', (e) => { if (e.target.matches('button')) show(e.target.value, customer); });
  onAct(page, {
    lines: async (id) => { const t = list.find((x) => String(x.id) === id); await dialog({ title: `${t.number} ${t.title}`, body: html`<div class="pk-form__wide">${billTable(t.bill)}</div>` }); },
    bill: async () => {
      const l = picked();
      if (!l.length || !await window.pk95ui.confirm({ title: l.length === 1 ? 'Ein Ticket als übergeben markieren?' : `${l.length} Tickets als übergeben markieren?`, text: `${hours(total(l))} berechnet. Die Tickets lassen sich danach nicht mehr ändern. Ihre CSV-Datei findest du dann unter „Übergeben“.`, button: 'Markieren', tone: 'blue' })) return false;
      await api('POST', '/billing', { ids: l.map((t) => t.id) });
      toast('Als übergeben markiert.');
      return true;
    },
  });
}

// --- log of the AI ---

export async function aiLog(page, { query }) {
  const [from, to] = period('month'), f = { from: query.get('from') || from, to: query.get('to') || to, task: query.get('task') || '' };
  const params = new URLSearchParams(Object.entries(f).filter(([, v]) => v)), d = await api('GET', '/ai/log?' + params);
  const total = (key) => d.sums.reduce((n, x) => n + x[key], 0), name = (id) => d.tasks.find((t) => t.id === id)?.name || id, count = (n) => n.toLocaleString('de-DE');
  const calls = total('calls'), unknown = total('unknown'), failed = total('failed');
  const stat = (symbol, value, label, small, tone = '') => html`<div class="pk-stat ${tone}">${icon(symbol)}<b>${value}</b><span>${label}<small>${small}</small></span></div>`;
  page.innerHTML = html`${head('KI-Protokoll', 'Wofür die KI benutzt wurde und was es gekostet hat', html`<a class="pk-btn pk-btn--plain" href="/settings/ai">${icon('cog')} Einstellungen</a><a class="pk-btn pk-btn--plain" href="/api/ai/log.csv?${params}" download>${icon('download')} Als CSV</a>`)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><div class="pk-segments" role="group" aria-label="Zeitraum">${[['today', 'Heute'], ['week', 'Woche'], ['month', 'Monat'], ['last', 'Letzter Monat']].map(([v, l]) => html`<button type="button" value="${v}" aria-pressed="${period(v).join() === [f.from, f.to].join()}">${l}</button>`)}</div>
      <form class="pk-filters"><div style="width: 150px"><input class="pk-input" type="date" name="from" value="${f.from}" aria-label="Von"></div><div style="width: 150px"><input class="pk-input" type="date" name="to" value="${f.to}" aria-label="Bis"></div><select class="pk-input" name="task" aria-label="Funktion">${c.options([['', 'Alle Funktionen'], ...d.tasks.map((t) => [t.id, t.name])], f.task)}</select></form></div></section>
    <div class="pk-stats"><section><h2>${day(f.from)} bis ${day(f.to)}</h2><div>${stat('euro', c.cost(total('cost')), 'Kosten', 'netto')}${stat('sparkles', count(calls), calls === 1 ? 'Aufruf' : 'Aufrufe', `${count(total('input') + total('output'))} Tokens`)}${stat('warn', count(failed), 'Fehler', 'ohne Antwort', failed ? 'pk-stat--yellow' : '')}</div></section></div>
    ${unknown ? html`<div class="pk-note pk-note--yellow"><div><b>Bei ${unknown === 1 ? 'einem Aufruf' : `${unknown} Aufrufen`} sind die Kosten unbekannt</b>Entweder fehlt der Preis des Modells in den Einstellungen, oder die Verbindung brach vor der Antwort ab. In der Summe sind sie nicht enthalten.</div></div>` : ''}
    ${d.sums.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Wofür</h2></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Funktion</th><th class="pk-table__num">Aufrufe</th><th class="pk-table__num">Eingabe</th><th class="pk-table__num">Ausgabe</th><th class="pk-table__num">Im Schnitt</th><th class="pk-table__num">Kosten</th></tr></thead><tbody>
      ${d.sums.map((x) => html`<tr><td><b>${name(x.task)}</b><small>${x.model}</small></td><td data-label="Aufrufe" class="pk-table__num">${count(x.calls)}</td><td data-label="Eingabe" class="pk-table__num">${count(x.input)}<small>${x.cached ? `${count(x.cached)} aus dem Cache` : ''}</small></td><td data-label="Ausgabe" class="pk-table__num">${count(x.output)}</td><td data-label="Im Schnitt" class="pk-table__num">${x.calls > x.unknown ? c.cost(x.cost / (x.calls - x.unknown)) : '–'}</td><td data-label="Kosten" class="pk-table__num"><b>${x.calls > x.unknown ? c.cost(x.cost) : 'unbekannt'}</b></td></tr>`)}</tbody></table></div></section>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Jeder Aufruf</h2></div>${d.items.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Zeit</th><th>Funktion</th><th>Für</th><th>Wer</th><th class="pk-table__num">Tokens</th><th class="pk-table__num">Dauer</th><th class="pk-table__num">Kosten</th></tr></thead><tbody>
      ${d.items.map((x) => html`<tr><td class="tk-num">${when(x.created)}</td><td data-label="Funktion"><span>${name(x.task)}<small>${x.model}</small>${x.error ? html`<small class="tk-bad">${x.error}</small>` : ''}</span></td><td data-label="Für"><span>${x.ticket_id ? html`<a class="pk-link" href="/tickets/${x.ticket_id}">${x.number}</a>` : ''}<small>${x.subject}</small>${x.ticket_id || x.subject ? '' : '–'}</span></td><td data-label="Wer">${x.user || 'Automatisch'}</td>
        <td data-label="Tokens" class="pk-table__num">${count(x.input)} + ${count(x.output)}</td><td data-label="Dauer" class="pk-table__num">${(x.duration / 1000).toLocaleString('de-DE', { maximumFractionDigits: 1 })} s</td><td data-label="Kosten" class="pk-table__num">${x.cost === null ? 'unbekannt' : c.cost(x.cost)}</td></tr>`)}</tbody></table></div>
      ${calls > d.items.length ? html`<div class="pk-panel__foot"><span>Die letzten ${d.items.length} von ${count(calls)}. Alle stehen in der CSV-Datei.</span></div>` : ''}` : c.empty('sparkles', 'Keine Aufrufe in diesem Zeitraum', 'Sobald die KI etwas liest oder schreibt, steht es hier.')}</section>
    <p class="pk-help">Tokens sind Eingabe + Ausgabe. Die Kosten sind aus den Preisen in den Einstellungen berechnet, netto. Hetzner rundet auf der Rechnung je Monat, Modell und Token-Art auf volle Cent auf, sie fällt deshalb etwas höher aus. Was gefragt und geantwortet wurde, steht hier nicht.</p>`;
  const form = page.querySelector('form'), show = (v) => go('/ai?' + new URLSearchParams(Object.entries(v).filter(([, x]) => x)), true);
  form.addEventListener('submit', (e) => e.preventDefault());
  form.addEventListener('change', () => show(c.values(form)));
  page.querySelector('.pk-segments').addEventListener('click', (e) => { if (e.target.value) { const [a, b] = period(e.target.value); show({ from: a, to: b, task: f.task }); } });
}

// --- customers ---

async function editCustomer(x) {
  const v = x || {};
  return dialog({
    title: x ? x.name : 'Neuer Kunde', wide: true, button: x ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', v.name, { required: true }), { required: true })}${field('Kundennummer', input('number', v.number))}
      ${field('Ansprechpartner', input('contact', v.contact))}${field('Telefon', input('phone', v.phone, { type: 'tel' }))}${field('E-Mail', input('email', v.email, { type: 'email' }))}${field('Straße', input('street', v.street))}
      ${field('PLZ', input('zip', v.zip))}${field('Ort', input('city', v.city))}
      ${field('Absender im Postfach', input('mail_match', v.mail_match, { placeholder: 'example.com, chef@example.org' }), { wide: true, help: 'Domains und weitere Adressen, durch Komma getrennt. E-Mails von dort gehören zu diesem Kunden. Keine Domain eintragen, die viele nutzen, etwa gmail.com.' })}
      ${field('Abrechnungstakt', select('interval', [['0', 'Wie allgemein'], ...c.intervals], v.interval || 0))}${field('Zusammenfassen', select('grouping', [['', 'Wie allgemein'], ...c.groupings], v.grouping))}
      ${field('Notiz', area('note', v.note, { rows: 3 }), { wide: true, help: 'Nur für euch, steht an jedem Ticket des Kunden.' })}
      ${x && isAdmin() ? html`<fieldset class="pk-group pk-form__wide"><legend>PK95 Monitoring</legend><p class="pk-help">${x.alerts ? 'Störungen bei diesem Kunden werden von selbst zu Tickets.' : 'Lass Störungen aus dem PK95 Monitoring dieses Kunden von selbst zu Tickets werden.'}</p><div class="pk-actions" style="margin-top: 8px"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-token>${x.alerts ? 'Neuen Zugang erstellen' : 'Zugang erstellen'}</button>${x.alerts ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-token-off>Zugang entfernen</button>` : ''}</div><div data-token-shown></div></fieldset>` : ''}${x ? check('archived', 'Archiviert', v.archived, 'Steht bei neuen Tickets nicht mehr zur Wahl.') : ''}`,
    ready: (el) => {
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
    save: async (f) => { const body = { ...v, ...f, interval: Number(f.interval) }; await api(x ? 'PUT' : 'POST', x ? `/customers/${x.id}` : '/customers', body); toast(x ? 'Gespeichert.' : 'Kunde angelegt.'); },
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
  page.innerHTML = html`${head('Kunden', list.length === 1 ? 'Ein Kunde' : `${list.length} Kunden`, html`<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neuer Kunde</button>`)}
    <section class="pk-panel pk-panel--flush">${list.length ? html`<div class="pk-panel__head">${searchBox('Name, Nummer, Ort')}</div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Kunde</th><th>Kontakt</th><th>Ort</th><th>Takt</th><th>Offen</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((x) => html`<tr class="${x.archived ? 'pk-table__off' : ''}"><td><button type="button" class="pk-link" data-act="edit" data-id="${x.id}">${x.name}</button><small>${x.number}${x.archived ? ' archiviert' : ''}</small></td><td data-label="Kontakt"><span>${x.contact}<small>${x.phone}</small></span></td><td data-label="Ort">${x.city}</td>
        <td data-label="Takt"><span>${x.interval ? c.nameIn(c.intervals, x.interval) : html`<span class="pk-muted">Wie allgemein</span>`}<small>${x.grouping ? c.nameIn(c.groupings, x.grouping) : ''}</small></span></td><td data-label="Offen">${x.open ? html`<a class="pk-link" href="/tickets?customer=${x.id}">${x.open === 1 ? 'Ein Ticket' : `${x.open} Tickets`}</a>` : html`<span class="pk-muted">–</span>`}</td>
        <td class="pk-table__act">${act('edit', x.id, `${x.name} bearbeiten`, 'pencil')}</td></tr>`)}</tbody></table></div>` : c.empty('user', 'Noch keine Kunden', 'Lege den ersten Kunden an.')}</section>`;
  searchable(page);
  onAct(page, { edit: (id) => editCustomer(list.find((x) => String(x.id) === id)) });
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
  page.innerHTML = html`${head('Leistungen', 'Was ihr macht, nach Zeit oder als Pauschale', isAdmin() ? html`<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neue Leistung</button>` : '')}
    <section class="pk-panel pk-panel--flush">${list.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Leistung</th><th>Art</th><th>Takt</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((x) => html`<tr class="${x.archived ? 'pk-table__off' : ''}"><td><b>${x.name}</b>${x.archived ? html`<small>archiviert</small>` : ''}</td><td data-label="Art">${x.unit === 'hour' ? 'Nach Zeit' : 'Pauschale'}</td><td data-label="Takt">${x.unit === 'flat' ? '–' : x.interval ? c.nameIn(c.intervals, x.interval) : html`<span class="pk-muted">Wie allgemein</span>`}</td>
        <td class="pk-table__act">${isAdmin() ? act('edit', x.id, `${x.name} bearbeiten`, 'pencil') : ''}</td></tr>`)}</tbody></table></div>` : c.empty('briefcase', 'Noch keine Leistungen', 'Zum Beispiel Fernwartung, Techniker vor Ort und Anfahrt. Ohne Leistung lässt sich keine Zeit eintragen.')}</section>`;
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
  page.innerHTML = html`${head('Material', html`<span data-count></span>`, html`${isAdmin() ? html`<button type="button" class="pk-btn pk-btn--plain" data-act="import">${icon('upload')} CSV importieren</button>` : ''}<button type="button" class="pk-btn" data-act="edit">${icon('plus')} Neuer Artikel</button>`)}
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
