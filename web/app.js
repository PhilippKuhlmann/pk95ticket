// The frame: sign-in, navigation and the router.
import { html, icon, api, state, can, field, input, check, onSubmit, oops, showProblem, Problem } from './core.js';
import * as tickets from './tickets.js';
import * as report from './report.js';
import * as pages from './pages.js';
import * as planning from './dispatch.js';
import { billing } from './billing.js';
import { contracts } from './contracts.js';
import { stats } from './stats.js';
import { trash } from './trash.js';
import { customerMonth, monthHours } from './months.js';
import { customer } from './customer.js';
import { templates } from './templates.js';
import { loadWatches } from './watch.js';
import { myDay } from './day.js';
import { projects, project } from './projects.js';
import { calendar } from './week.js';
import { search } from './search.js';
import { setMentions } from './mentions.js';
import { resumeCall, dropCall } from './call.js';
import * as settings from './settings.js';
import { passkeyProblem, usePasskey } from './passkey.js';
import './pickcustomer.js';

const routes = [
  [/^\/day$/, 'day', 'Mein Tag', myDay],
  [/^\/overview$/, 'overview', 'Übersicht', tickets.overview],
  [/^\/search$/, 'search', 'Suche', search],
  [/^\/tickets$/, 'tickets', 'Tickets', tickets.list],
  [/^\/trash$/, 'tickets', 'Papierkorb', trash, ['admin']],
  [/^\/tickets\/(\d+)$/, 'tickets', 'Ticket', tickets.detail],
  [/^\/tickets\/nr\/([^/]+)$/, 'tickets', 'Ticket', async (page, { params }) => { const { id } = await api('GET', `/numbers/${params[0]}`); go(`/tickets/${id}`, true); }],
  [/^\/tickets\/(\d+)\/report$/, 'tickets', 'Arbeitsbericht', report.preview],
  [/^\/projects$/, 'projects', 'Projekte', projects],
  [/^\/projects\/(\d+)$/, 'projects', 'Projekt', project],
  [/^\/reports\/(\d+)$/, 'tickets', 'Arbeitsbericht', report.signed],
  [/^\/dispatch$/, 'dispatch', 'Disposition', planning.dispatch, ['plan']],
  [/^\/calendar(?:\/times)?$/, 'calendar', 'Einsatzplan', calendar],
  [/^\/times$/, 'times', 'Zeiten', pages.times],
  [/^\/times\/month$/, 'times', 'Arbeitszeit im Monat', monthHours],
  [/^\/inbox$/, 'inbox', 'Postfach', pages.inbox, ['plan']],
  [/^\/billing$/, 'billing', 'Abrechnung', billing, ['judge', 'handover']],
  [/^\/contracts$/, 'contracts', 'Verträge', contracts],
  [/^\/stats$/, 'stats', 'Auswertung', stats, ['plan', 'judge', 'handover']],
  [/^\/customers\/(\d+)$/, 'customers', 'Kunde', customer],
  [/^\/customers\/(\d+)\/month$/, 'customers', 'Monatsbericht', customerMonth, ['plan', 'judge', 'handover']],
  [/^\/customers$/, 'customers', 'Kunden', pages.customers],
  [/^\/templates$/, 'templates', 'Vorlagen', templates, ['catalog']],
  [/^\/services$/, 'services', 'Leistungen', pages.services, ['catalog']],
  [/^\/materials$/, 'materials', 'Material', pages.materials, ['catalog']],
  [/^\/ai$/, 'ai', 'KI-Protokoll', pages.aiLog, ['admin']],
  [/^\/settings(?:\/([a-z-]+))?$/, 'settings', 'Einstellungen', settings.page],
];
const nav = [
  ['/day', 'day', 'sun', 'Mein Tag'], ['/overview', 'overview', 'home', 'Übersicht'], ['/tickets', 'tickets', 'list', 'Tickets'], ['/projects', 'projects', 'rocket', 'Projekte'], ['/dispatch', 'dispatch', 'apps', 'Disposition', ['plan']], ['/calendar', 'calendar', 'calendar', 'Einsatzplan'],
  ['/times', 'times', 'clock', 'Zeiten'], ['/inbox', 'inbox', 'mail', 'Postfach', ['plan']], ['/contracts', 'contracts', 'sync', 'Verträge'], ['/billing', 'billing', 'upload', 'Abrechnung', ['judge', 'handover']], ['/stats', 'stats', 'chart', 'Auswertung', ['plan', 'judge', 'handover']],
  'Stammdaten', ['/customers', 'customers', 'user', 'Kunden'], ['/services', 'services', 'briefcase', 'Leistungen', ['catalog']], ['/materials', 'materials', 'box', 'Material', ['catalog']], ['/templates', 'templates', 'copy', 'Vorlagen', ['catalog']],
  ['Verwaltung', ['admin']], ['/ai', 'ai', 'sparkles', 'KI-Protokoll', ['admin']], ['/settings', 'settings', 'cog', 'Einstellungen', ['admin']],
];

function frame() {
  const initials = state.user.name.split(/\s+/).map((w) => w[0]).slice(0, 2).join('').toUpperCase();
  document.body.innerHTML = html`
  <header class="pk-topbar">
    <div>
      <button type="button" class="pk-iconbtn pk-iconbtn--bar" data-pk-menu aria-label="Menü ein- oder ausblenden">${icon('menu')}</button>
      <a class="pk-brand" href="/"><img src="/logo.svg" alt=""><span>PK95 Ticket</span></a>
      ${state.settings.company ? html`<span class="pk-tag pk-instance">${state.settings.company}</span>` : ''}
    </div>
    <div>
      <a class="pk-iconbtn pk-iconbtn--bar" href="/search" aria-label="Suchen" data-pk-tip="Suchen (Taste /)">${icon('search')}</a>
      ${can('work', 'plan') ? html`<button type="button" class="pk-iconbtn pk-iconbtn--bar" id="call" aria-label="Anruf annehmen" data-pk-tip="Anruf annehmen">${icon('phone')}<span class="tk-num"></span></button>` : ''}
      <details class="pk-menu" id="bell" hidden><summary class="pk-iconbtn pk-iconbtn--bar tk-bell" aria-label="Erwähnungen">${icon('bell')}<span class="pk-count"></span></summary><div class="pk-menu__box"></div></details>
      <details class="pk-menu" id="watches" hidden><summary class="pk-btn pk-btn--plain pk-btn--small tk-timer" aria-label="Stoppuhren"></summary><div class="pk-menu__box"></div></details>
      <button type="button" class="pk-iconbtn pk-iconbtn--bar" data-pk-theme aria-label="Zwischen hell und dunkel wechseln">${icon('moon')}${icon('sun')}</button>
      <details class="pk-menu"><summary class="pk-user" aria-label="Benutzermenü"><span class="pk-avatar">${initials}</span><span class="pk-only-large">${state.user.name}</span></summary>
        <div class="pk-menu__box"><p>Angemeldet als <b>${state.user.login}</b><br>${state.user.role_names.join(', ')}</p><a href="/settings/account">${icon('key')} Mein Konto</a><hr><button type="button" class="red" id="logout">${icon('logout')} Abmelden</button></div></details>
    </div>
  </header>
  <div class="pk-frame">
    <nav class="pk-sidebar" aria-label="Seitenleiste"><ul class="pk-nav">${nav.map((n) => typeof n === 'string' ? html`<li class="pk-nav__head">${n}</li>` : n.length === 2 ? (can(...n[1]) ? html`<li class="pk-nav__head">${n[0]}</li>` : '')
    : n[4] && !can(...n[4]) ? '' : html`<li><a href="${n[0]}" data-nav="${n[1]}">${icon(n[2])}<span>${n[3]}</span></a></li>`)}</ul>
      <div class="pk-sidebar__foot">PK95 Ticket ${state.version}</div></nav>
    <div class="pk-scrim"></div>
    <main class="pk-main" id="main"></main>
  </div>`;
  document.getElementById('logout').addEventListener('click', async () => { try { await api('POST', '/logout'); dropCall(); location.href = '/'; } catch (e) { oops(e); } });
}

let visit = 0;
/** Shows the page of the current address. */
export async function show() {
  const mine = ++visit;
  // technicians begin with their own work, everybody else with the whole, unless they chose otherwise
  if (location.pathname === '/') history.replaceState(null, '', !state.home && (can('plan', 'judge', 'handover') || !can('work')) ? '/overview' : '/day');
  const path = location.pathname.replace(/(.)\/$/, '$1');
  const route = routes.find(([pattern]) => pattern.test(path));
  const main = document.getElementById('main');
  document.querySelectorAll('[data-nav]').forEach((a) => a.dataset.nav === route?.[1] ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current'));
  document.title = `PK95 Ticket - ${route?.[2] || 'Nicht gefunden'}`;
  // each visit draws into its own element: a slow page never overwrites the next one
  const page = document.createElement('div');
  page.className = 'pk-stack';
  try {
    if (!route || (route[4] && !can(...route[4]))) throw new Problem('Diese Seite gibt es nicht.', {}, 404);
    await route[3](page, { params: path.match(route[0]).slice(1), query: new URLSearchParams(location.search), title: (t) => { if (mine === visit) document.title = `PK95 Ticket - ${t}`; } });
  } catch (error) {
    if (!(error instanceof Problem)) console.error(error);
    const lost = error.status === 404, out = error.status === 401;
    page.innerHTML = html`<div class="pk-note pk-note--${lost ? 'yellow' : 'red'}" role="alert"><div><b>${lost ? 'Nicht gefunden' : out ? 'Abgemeldet' : 'Die Seite lässt sich nicht laden'}</b>${error instanceof Problem ? error.message : 'Da ist etwas schiefgegangen.'}</div>
      <a class="pk-btn pk-btn--plain pk-btn--small" href="${lost ? '/' : location.pathname}" ${out ? 'data-reload' : ''}>${lost ? 'Zur Übersicht' : 'Neu laden'}</a></div>`;
  }
  if (mine !== visit) return;
  main.replaceChildren(page);
  api('GET', '/pulse').then((p) => { rev = p.rev; setMentions(p.mentions); }).catch(() => {});
}

// --- pages keep themselves up to date, but never under somebody's fingers ---

let rev = '';
const live = ['day', 'overview', 'tickets', 'inbox', 'dispatch', 'calendar'];
const busy = () => document.querySelector('dialog[open], details.pk-menu[open], .tk-arrange') || document.getElementById('main').contains(document.activeElement) && document.activeElement.matches('input, textarea, select, button')
  || document.querySelector('[data-pick]:checked')
  || [...document.querySelectorAll('#main textarea')].some((t) => t.value !== t.defaultValue);
async function pulse() {
  if (!state.user || document.hidden) return;
  try {
    const p = await api('GET', '/pulse');
    setMentions(p.mentions);
    if (!rev || p.rev === rev) { rev = p.rev; return; }
    const key = document.querySelector('[data-nav][aria-current]')?.dataset.nav;
    if (!live.includes(key) || /\/report/.test(location.pathname)) return;
    if (document.querySelector('.tk-chatbox')) return; // its own news; the page is drawn anew when it closes
    if (busy()) {
      if (!document.querySelector('[data-news]')) document.getElementById('main').insertAdjacentHTML('afterbegin', html`<div class="pk-note tk-news" role="status" data-news><div><b>Es gibt Neues</b>Deine Eingaben bleiben, bis du aktualisierst.</div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-news-show>Aktualisieren</button></div>`);
      return;
    }
    const top = window.scrollY;
    await show();
    window.scrollTo(0, top);
  } catch { /* the next one will do */ }
}
setInterval(pulse, 20000);
document.addEventListener('visibilitychange', pulse);
document.addEventListener('click', (e) => { if (e.target.closest('[data-news-show]')) show(); });

/** Goes to another page of the app. */
export function go(path, replace) {
  history[replace ? 'replaceState' : 'pushState'](null, '', path);
  document.documentElement.classList.remove('pk-menu-open');
  if (!replace) window.scrollTo(0, 0);
  return show();
}
document.addEventListener('tk-go', (e) => go(e.detail.path, e.detail.replace));
document.addEventListener('tk-reload', () => show());
// a page brought itself up to date: that is no news
document.addEventListener('tk-seen', () => api('GET', '/pulse').then((p) => { rev = p.rev; }).catch(() => {}));
document.addEventListener('keydown', (e) => {
  if (!state.user || document.querySelector('dialog[open]')) return;
  const typing = e.target.matches?.('input, textarea, select, [contenteditable]');
  if (!typing && !e.altKey && !e.metaKey && !e.ctrlKey && !e.shiftKey) document.querySelector(`[data-step="${CSS.escape(e.key)}"]`)?.click(); // from week to week
  if ((e.key === '/' && !typing && !e.metaKey && !e.ctrlKey) || (e.key.toLowerCase() === 'k' && (e.metaKey || e.ctrlKey))) { e.preventDefault(); go('/search'); }
});
window.addEventListener('popstate', () => { if (state.user) show(); });
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[href^="/"]');
  if (!a || !state.user || e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || a.target || a.hasAttribute('download') || 'reload' in a.dataset || a.getAttribute('href').startsWith('/api/')) return;
  e.preventDefault();
  go(a.getAttribute('href'));
});

// --- sign-in and first start ---

function sheet(strip, body, foot) {
  document.title = `PK95 Ticket - ${strip}`;
  document.body.innerHTML = html`<div class="pk-sheetpage">
    <button type="button" class="pk-iconbtn pk-iconbtn--bar pk-sheetpage__corner" data-pk-theme aria-label="Zwischen hell und dunkel wechseln">${icon('moon')}${icon('sun')}</button>
    <main class="pk-sheet"><div class="pk-sheet__strip"><span>${strip}</span><span>${state.version}</span></div>
      <div class="pk-sheet__body"><h1 class="pk-sheet__brand"><img src="/logo.svg" alt=""><span>PK95 Ticket</span></h1>${body}</div>
      <div class="pk-sheet__foot">${foot}</div></main></div>`;
  return document.querySelector('form');
}
const password = (name, auto, value = '') => (id) => html`<div class="pk-inputwrap"><input class="pk-input" id="${id}" name="${name}" type="password" autocomplete="${auto}" value="${value}" required><button type="button" class="pk-iconbtn" data-pk-password aria-pressed="false" aria-label="Passwort anzeigen">${icon('eye')}</button></div>`;

function signIn() {
  const form = sheet('Anmeldung', html`${state.demo ? html`<div class="pk-note pk-note--slim">${icon('info')}<div><b>Demo:</b> demo / pk95-demo-2026</div></div>` : ''}
    <form>${field('Benutzername', input('login', state.demo ? 'demo' : '', { autocomplete: 'username', required: true, autocapitalize: 'none' }))}
    ${field('Passwort', password('password', 'current-password', state.demo ? 'pk95-demo-2026' : ''))}
    ${check('remember', 'Angemeldet bleiben')}<button type="submit" class="pk-btn pk-btn--wide">Anmelden</button></form>
    ${state.passkeys && !passkeyProblem() ? html`<div class="pk-or">oder</div><button type="button" class="pk-btn pk-btn--plain pk-btn--wide" data-passkey>${icon('key')} Mit Passkey anmelden</button>` : ''}`, 'Tickets, Zeiten und Material für die IT.');
  onSubmit(form, async (v) => { await api('POST', '/login', { ...v, password: form.elements.password.value }); await start(); });
  document.querySelector('[data-passkey]')?.addEventListener('click', async (e) => {
    const b = e.currentTarget;
    b.disabled = true;
    try {
      const o = await api('POST', '/login/passkey/begin');
      await api('POST', '/login/passkey', { id: o.id, remember: form.elements.remember.checked, credential: await usePasskey(o.options) });
      await start();
    } catch (error) { showProblem(form, error); } finally { b.disabled = false; }
  });
  (state.demo ? form.querySelector('[type=submit]') : form.elements.login).focus();
}
function setup() {
  const form = sheet('Einrichtung', html`<p class="pk-muted">Lege den ersten Administrator an. Den Code findest du im Protokoll des Servers.</p>
    <form>${field('Code', input('code', '', { required: true, autocomplete: 'off' }))}${field('Dein Name', input('name', '', { required: true, autocomplete: 'name' }))}
    ${field('Benutzername', input('login', '', { required: true, autocomplete: 'username', autocapitalize: 'none' }))}
    ${field('Passwort', password('password', 'new-password'), { help: 'Mindestens 10 Zeichen.' })}<button type="submit" class="pk-btn pk-btn--wide">Einrichten</button></form>`, 'Tickets, Zeiten und Material für die IT.');
  onSubmit(form, async (v) => { await api('POST', '/setup', { ...v, password: form.elements.password.value }); await start(); });
}

async function start() {
  try {
    Object.assign(state, { user: null, setup: false, passkeys: false }, await api('GET', '/session'));
  } catch (error) {
    document.body.innerHTML = html`<div class="pk-pad"><div class="pk-note pk-note--red" role="alert"><div>${error.message}</div><a class="pk-btn pk-btn--plain pk-btn--small" href="">Neu laden</a></div></div>`;
    return;
  }
  if (state.setup) setup(); else if (!state.user) signIn(); else { frame(); loadWatches().catch(() => {}); resumeCall(); await show(); }
}
start();
