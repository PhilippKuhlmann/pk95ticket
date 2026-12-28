// The portal for customers: their tickets, what was written, and a way to write. It knows nothing of
// the app inside and speaks to its own routes only.
import * as c from './core.js';
import { paper } from './report.js';
const { html, icon, state, field, input, area, check, onSubmit, oops, day, when } = c;

state.formal = true;
const api = (method, path, body) => c.api(method, '/portal' + path, body);
let me = {};
const names = { new: ['Eingegangen', 'pk-badge--blue'], open: ['In Arbeit', 'pk-badge--yellow'], waiting: ['Wartet', ''], done: ['Erledigt', 'pk-badge--green'] };
const badge = (t) => html`<span class="pk-badge ${names[t.status][1]}">${names[t.status][0]}</span>`;
const title = (text) => { document.title = `${text} - ${me.company || 'Kundenportal'}`; };

function sheet(strip, body) {
  title(strip);
  document.body.innerHTML = html`<div class="pk-sheetpage"><button type="button" class="pk-iconbtn pk-iconbtn--bar pk-sheetpage__corner" data-pk-theme aria-label="Zwischen hell und dunkel wechseln">${icon('moon')}${icon('sun')}</button>
    <main class="pk-sheet"><div class="pk-sheet__strip"><span>${strip}</span></div><div class="pk-sheet__body"><h1 class="pk-sheet__brand"><span>${me.company || 'Kundenportal'}</span></h1>${body}</div><div class="pk-sheet__foot">Ihre Anliegen und wie weit wir sind.</div></main></div>`;
  return document.querySelector('form');
}
const password = (name, auto, value = '') => (id) => html`<div class="pk-inputwrap"><input class="pk-input" id="${id}" name="${name}" type="password" autocomplete="${auto}" value="${value}" required><button type="button" class="pk-iconbtn" data-pk-password aria-pressed="false" aria-label="Passwort anzeigen">${icon('eye')}</button></div>`;

function signIn() {
  const form = sheet('Kundenportal', html`${me.demo ? html`<div class="pk-note pk-note--slim">${icon('info')}<div><b>Demo:</b> erika@muster.example / pk95-demo-2026</div></div>` : ''}
    <form>${field('E-Mail-Adresse', input('email', me.demo ? 'erika@muster.example' : '', { type: 'email', autocomplete: 'username', required: true }))}${field('Passwort', password('password', 'current-password', me.demo ? 'pk95-demo-2026' : ''))}
    ${check('remember', 'Angemeldet bleiben')}<button type="submit" class="pk-btn pk-btn--wide">Anmelden</button></form><p class="pk-help">Passwort vergessen oder noch kein Zugang? Melden Sie sich kurz bei uns, wir schicken Ihnen einen neuen Link.</p>`);
  onSubmit(form, async (v) => { await api('POST', '/login', { ...v, password: form.elements.password.value }); await start(); });
  (me.demo ? form.querySelector('[type=submit]') : form.elements.email).focus();
}

async function invited() {
  const token = location.hash.slice(1);
  let who;
  try { who = await api('POST', '/invite/check', { token }); } catch (error) {
    sheet('Einladung', html`<div class="pk-note pk-note--yellow" role="alert"><div>${error.message}</div></div><a class="pk-btn pk-btn--plain pk-btn--wide" href="/portal">Zur Anmeldung</a>`);
    return;
  }
  const form = sheet('Einladung', html`<p>Guten Tag ${who.name}, legen Sie hier Ihr Passwort fest.</p><form><input type="email" name="email" value="${who.email}" autocomplete="username" hidden>${field('Neues Passwort', password('password', 'new-password'), { help: 'Mindestens 10 Zeichen. Sie melden sich damit und mit Ihrer E-Mail-Adresse an.' })}<button type="submit" class="pk-btn pk-btn--wide">Passwort speichern</button></form>`);
  onSubmit(form, async () => {
    await api('POST', '/invite', { token, password: form.elements.password.value });
    history.replaceState(null, '', '/portal'); // the used link need not stay in the history
    await start();
  });
  form.elements.password.focus();
}

function frame() {
  document.body.innerHTML = html`<header class="pk-topbar"><div><a class="pk-brand" href="/portal"><span>${me.company || 'Kundenportal'}</span></a><span class="pk-tag pk-instance">Kundenportal</span></div>
    <div><button type="button" class="pk-iconbtn pk-iconbtn--bar" data-pk-theme aria-label="Zwischen hell und dunkel wechseln">${icon('moon')}${icon('sun')}</button>
      <details class="pk-menu"><summary class="pk-user" aria-label="Benutzermenü"><span class="pk-avatar">${me.contact.name.split(/\s+/).map((w) => w[0]).slice(0, 2).join('').toUpperCase()}</span><span class="pk-only-large">${me.contact.name}</span></summary><div class="pk-menu__box"><p>${me.contact.customer}<br>${me.contact.email}</p><button type="button" class="red" id="logout">${icon('logout')} Abmelden</button></div></details></div></header>
    <main class="tk-portal pk-stack" id="main"></main>`;
  document.getElementById('logout').addEventListener('click', async () => { try { await api('POST', '/logout'); location.href = '/portal'; } catch (e) { oops(e); } });
}

async function list(page) {
  title('Ihre Tickets');
  const all = await api('GET', '/tickets'), open = all.filter((t) => t.status !== 'done'), done = all.filter((t) => t.status === 'done');
  const table = (rows) => html`<ul class="pk-answers">${rows.map((t) => html`<li><a href="/portal/tickets/${t.id}"><span class="pk-answers__text"><b>${t.title}</b><small>${t.number} · ${when(t.created)}${t.contact ? ` · ${t.contact}` : ''}</small></span><span class="pk-answers__side">${badge(t)}</span></a></li>`)}</ul>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Ihre Tickets</h1><p>${me.contact.customer}</p></div><div class="pk-actions"><a class="pk-btn" href="/portal/new">${icon('plus')} Neues Anliegen</a></div></div>
    ${me.text ? html`<div class="pk-note"><div class="tk-text">${me.text}</div></div>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Offen</h2></div>${open.length ? table(open) : c.empty('check', 'Nichts offen', 'Brauchen Sie etwas, schreiben Sie uns.')}</section>
    ${done.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Erledigt</h2></div>${table(done)}</section>` : ''}
    ${me.company_contact ? html`<p class="pk-help tk-text">${me.company_contact}</p>` : ''}`;
}

const files = (id) => html`<input class="pk-input" id="${id}" name="files" type="file" multiple>`;
function form(el, values) {
  const body = new FormData();
  for (const [k, v] of Object.entries(values)) if (k !== 'files') body.append(k, v);
  for (const f of el.querySelector('[name=files]').files) body.append('files', f);
  return body;
}

function fresh(page) {
  title('Neues Anliegen');
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/portal">${icon('back')} Ihre Tickets</a><h1>Neues Anliegen</h1></div></div><section class="pk-panel"><form class="pk-stack">
    ${field('Worum geht es?', input('title', '', { required: true, maxlength: 200, placeholder: 'Zum Beispiel: Drucker am Empfang druckt nicht' }), { required: true })}
    ${field('Beschreibung', area('text', '', { required: true, rows: 7, maxlength: 20000, placeholder: 'Was passiert genau, seit wann, und an welchem Gerät?' }), { required: true })}
    ${field('Fotos oder Dateien', files, { help: 'Ein Bild der Fehlermeldung hilft uns oft am meisten. Bis zu 10 Dateien, zusammen 25 MB.' })}
    ${check('blocked', 'Ich kann deswegen nicht arbeiten')}<div class="pk-actions pk-actions--end"><button type="submit" class="pk-btn">Absenden</button></div></form></section>`;
  const el = page.querySelector('form');
  onSubmit(el, async (v) => { const { id } = await api('POST', '/tickets', form(el, v)); c.toast('Ihr Anliegen ist bei uns eingegangen.'); go(`/portal/tickets/${id}`, true); });
}

async function ticket(page, id) {
  const t = await api('GET', `/tickets/${id}`), src = (f) => `/api/portal/tickets/${t.id}/files/${f.id}`, picture = (f) => /^image\/(png|jpeg|gif|webp)$/.test(f.mime);
  title(t.number);
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/portal">${icon('back')} Ihre Tickets</a><h1>${t.title} ${badge(t)}</h1><p>${t.number} · ${when(t.created)}</p></div></div>
    ${t.appointments.length ? html`<section class="pk-panel pk-stack"><h2 class="pk-panel__title">Termine</h2>${t.appointments.map((a) => html`<p><b>${c.weekday(a.day)}, ${day(a.day)}</b>, ${a.start} bis ${c.endOf(a.start, a.minutes)} Uhr, ${a.user} ${a.answer === 'yes' ? html`<span class="pk-badge pk-badge--green">Zugesagt</span>` : a.answer === 'other' ? html`<span class="pk-badge pk-badge--yellow">Anderer Termin gewünscht</span>` : ''}</p>${a.open ? html`<div class="pk-actions">${a.answer === 'yes' ? '' : html`<button type="button" class="pk-btn pk-btn--small" data-yes="${a.id}">Passt</button>`}<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-other="${a.id}">Anderer Termin</button></div>` : ''}`)}</section>` : ''}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Nachrichten</h2></div>${t.messages.length ? html`<ul class="pk-list tk-thread">${t.messages.map((m) => html`<li class="${m.own ? '' : 'tk-theirs'}"><time>${when(m.created)}</time><div><b>${m.own ? m.author : `${m.author}, ${me.company}`}</b><p class="tk-text">${m.text}</p>
      ${m.files.some(picture) ? html`<div class="tk-pictures">${m.files.filter(picture).map((f) => html`<a href="${src(f)}" target="_blank" rel="noopener"><img src="${src(f)}" alt="${f.name}" loading="lazy"></a>`)}</div>` : ''}${m.files.filter((f) => !picture(f)).map((f) => html`<a class="pk-link" href="${src(f)}" target="_blank" rel="noopener">${f.name}</a> <small>${c.fileSize(f.size)}</small><br>`)}</div></li>`)}</ul>` : c.empty('mail', 'Noch keine Nachrichten', 'Schreiben Sie uns, wenn Sie etwas ergänzen möchten.')}</section>
    ${t.reports.length ? html`<section class="pk-panel pk-stack"><h2 class="pk-panel__title">Arbeitsberichte</h2>${t.reports.map((r) => html`<a class="pk-link" href="/portal/tickets/${t.id}/reports/${r.id}">Unterschrieben von ${r.signer}, ${when(r.created)}</a>`)}</section>` : ''}
    ${t.closed ? html`<div class="pk-note"><div>Dieses Ticket ist abgeschlossen. Für etwas Neues legen Sie bitte ein neues Anliegen an.</div></div>` : html`<section class="pk-panel"><form class="pk-stack">${field(t.status === 'done' ? 'Noch etwas offen? Mit einer Nachricht nehmen wir es wieder auf.' : 'Nachricht an uns', area('text', '', { required: true, rows: 4, maxlength: 20000 }))}${field('Fotos oder Dateien', files)}<div class="pk-actions pk-actions--end"><button type="submit" class="pk-btn">Senden</button></div></form></section>`}`;
  page.addEventListener('click', async (e) => {
    const yes = e.target.closest('[data-yes]')?.dataset.yes, other = e.target.closest('[data-other]')?.dataset.other;
    if (!yes && !other) return;
    try {
      if (yes) { await api('POST', `/tickets/${t.id}/appointments/${yes}`, { answer: 'yes' }); c.toast('Danke, der Termin steht.'); show(); return; }
      if (await c.dialog({ title: 'Anderer Termin', button: 'Absenden', body: field('Wann passt es Ihnen?', area('text', '', { required: true, rows: 4, maxlength: 2000, placeholder: 'Zum Beispiel: Mittwoch oder Donnerstag ab 14 Uhr' }), { required: true, wide: true }), save: async (f) => { await api('POST', `/tickets/${t.id}/appointments/${other}`, { answer: 'other', text: f.text }); } })) { c.toast('Wir melden uns mit einem neuen Vorschlag.'); show(); }
    } catch (error) { oops(error); }
  });
  const el = page.querySelector('main form, section form');
  if (el) onSubmit(el, async (v) => { await api('POST', `/tickets/${t.id}/messages`, form(el, v)); c.toast('Gesendet.'); show(); });
}

async function report(page, id, number) {
  title('Arbeitsbericht');
  const r = await api('GET', `/tickets/${id}/reports/${number}`);
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/portal/tickets/${id}">${icon('back')} ${r.data.number}</a><h1>Arbeitsbericht</h1></div><div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain" data-print>${icon('download')} Drucken oder als PDF</button></div></div>${paper(r.data, r)}`;
  page.querySelector('[data-print]').addEventListener('click', () => window.print());
}

const routes = [[/^\/portal$/, list], [/^\/portal\/new$/, fresh], [/^\/portal\/tickets\/(\d+)$/, ticket], [/^\/portal\/tickets\/(\d+)\/reports\/(\d+)$/, report]];
let visit = 0;
async function show() {
  const mine = ++visit, path = location.pathname.replace(/(.)\/$/, '$1'), route = routes.find(([p]) => p.test(path)), page = document.createElement('div');
  page.className = 'pk-stack';
  try {
    if (!route) throw new c.Problem('Diese Seite gibt es nicht.', {}, 404);
    await route[1](page, ...path.match(route[0]).slice(1));
  } catch (error) {
    if (error.status === 401) { await start(); return; }
    page.innerHTML = html`<div class="pk-note pk-note--yellow" role="alert"><div>${error instanceof c.Problem ? error.message : 'Da ist etwas schiefgegangen.'}</div><a class="pk-btn pk-btn--plain pk-btn--small" href="/portal">Zu Ihren Tickets</a></div>`;
  }
  if (mine === visit) document.getElementById('main').replaceChildren(page);
}
function go(path, replace) { history[replace ? 'replaceState' : 'pushState'](null, '', path); window.scrollTo(0, 0); return show(); }
window.addEventListener('popstate', () => { if (me.contact) show(); });
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[href^="/portal"]');
  if (!a || !me.contact || e.button || e.metaKey || e.ctrlKey || e.shiftKey || a.target) return;
  e.preventDefault();
  go(a.getAttribute('href'));
});

async function start() {
  try { me = await api('GET', '/session'); } catch (error) {
    document.body.innerHTML = html`<div class="pk-pad"><div class="pk-note pk-note--yellow" role="alert"><div>${error.message}</div></div></div>`;
    return;
  }
  if (location.pathname === '/portal/invite') await invited(); else if (!me.contact) signIn(); else { frame(); await show(); }
}
start();
