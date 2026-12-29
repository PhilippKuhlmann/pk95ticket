// One search for everything: tickets with all their texts, customers and mails.
import * as c from './core.js';
import { ticketBadges } from './tickets.js';
const { html, icon, api, oops, when } = c;

const kinds = { description: 'Beschreibung', note: 'Notiz', mail: 'E-Mail', portal: 'Kundenportal', reply: 'Antwort', event: 'Verlauf', ai: 'KI', chat: 'Gespräch mit der KI', time: 'Tätigkeit', task: 'Checkliste', material: 'Material', file: 'Datei' };
const plain = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** A text with the words of the search marked. */
const marked = (text, words) => words.length ? String(text).split(new RegExp(`(${words.map(plain).join('|')})`, 'giu')).map((p, i) => i % 2 ? html`<mark>${p}</mark>` : p) : text;

export async function search(page, { query }) {
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Suche</h1><p>In Tickets, Verlauf, E-Mails, Gesprächen mit der KI, Zeiten, Dateinamen und Kunden</p></div></div>
    <form role="search" class="tk-search"><label class="pk-search">${icon('search')}<span class="pk-sr">Wonach suchst du?</span><input class="pk-input" name="q" type="search" value="${query.get('q') || ''}" placeholder="Zum Beispiel: sommer datenbank" autocomplete="off" maxlength="200"></label></form><div class="pk-stack" data-found aria-live="polite"></div>`;
  const form = page.querySelector('form'), out = page.querySelector('[data-found]'), field = form.elements.q;
  let run = 0;
  const draw = async () => {
    const mine = ++run, q = field.value.trim(), words = q.split(/\s+/).filter(Boolean).sort((a, b) => b.length - a.length);
    if (page.isConnected) history.replaceState(null, '', '/search' + (q ? '?q=' + encodeURIComponent(q) : ''));
    if (q.length < 2) { out.innerHTML = c.empty('search', 'Wonach suchst du?', 'Mehrere Wörter dürfen an verschiedenen Stellen eines Tickets stehen, zum Beispiel der Kunde und ein Wort aus einer Notiz.'); return; }
    const d = await api('GET', '/search?q=' + encodeURIComponent(q));
    if (mine !== run) return;
    if (!d.tickets.length && !d.customers.length && !d.projects.length && !d.mails.length) { out.innerHTML = c.empty('search', 'Nichts gefunden', 'Versuch es mit weniger oder kürzeren Wörtern.'); return; }
    out.innerHTML = html`${d.customers.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Kunden</h2></div><ul class="pk-list tk-found">${d.customers.map((x) => html`<li><div><a class="pk-link" href="/customers/${x.id}">${marked(x.name, words)}</a><small>${marked([x.number, x.contact, x.phone, x.city].filter(Boolean).join(' · '), words)}</small></div></li>`)}</ul></section>` : ''}
      ${d.projects.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Projekte</h2></div><ul class="pk-list tk-found">${d.projects.map((p) => html`<li><div><a class="pk-link" href="/projects/${p.id}">${marked(p.title, words)}</a><small>${marked([p.number, p.customer].filter(Boolean).join(' · '), words)} · ${p.tickets_done} von ${p.tickets} erledigt</small></div></li>`)}</ul></section>` : ''}
      ${d.tickets.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Tickets</h2></div><ul class="pk-list tk-found">${d.tickets.map(({ ticket: t, places }) => html`<li><div><a class="pk-link" href="/tickets/${t.id}">${marked(t.title, words)}</a> <span class="pk-actions tk-inline">${c.statusBadge(t)}${ticketBadges(t)}</span><small>${marked([t.number, t.customer, t.contact].filter(Boolean).join(' · '), words)}</small>
        ${places.map((p) => html`<p class="tk-place"><b>${kinds[p.kind] || p.kind}${p.created && p.kind !== 'time' && p.kind !== 'description' ? `, ${when(p.created).split(',')[0]}` : ''}:</b> ${marked(p.text, words)}</p>`)}</div></li>`)}</ul>${d.more ? html`<div class="pk-panel__foot"><span>Es gibt noch mehr Treffer. Ein weiteres Wort grenzt sie ein.</span></div>` : ''}</section>` : ''}
      ${d.mails.length ? html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">E-Mails ohne Ticket</h2><a class="pk-link" href="/inbox">Postfach</a></div><ul class="pk-list tk-found">${d.mails.map((m) => html`<li><div><b>${marked(m.subject || 'Ohne Betreff', words)}</b><small>${marked(m.from_name || m.from_email, words)} · ${when(m.received)} · ${m.info}</small></div></li>`)}</ul></section>` : ''}`;
  };
  form.addEventListener('submit', (e) => { e.preventDefault(); draw().catch(oops); });
  form.addEventListener('input', c.later(() => draw().catch(oops)));
  await draw();
  setTimeout(() => { if (page.isConnected) { field.focus(); field.select(); } });
}
