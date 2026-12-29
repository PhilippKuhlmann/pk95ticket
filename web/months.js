// What happened in a month: the report for a customer, and the working hours of the staff.
import * as c from './core.js';
import { go } from './tickets.js';
const { html, icon, api, state, can, hours, day } = c;

const iso = (d) => c.isoDay(d).slice(0, 7);
const at = (month) => new Date(month + '-15T12:00');
const shift = (month, n) => { const d = at(month); d.setMonth(d.getMonth() + n); return iso(d); };
export const monthName = (month) => at(month).toLocaleDateString('de-DE', { month: 'long', year: 'numeric' });
/** At the beginning of a month one looks at the one before. */
const usual = () => { const now = new Date(); return now.getDate() <= 10 ? shift(iso(now), -1) : iso(now); };
const steps = (month, link) => html`<nav class="tk-weeks" aria-label="Monat wählen"><a class="pk-btn pk-btn--plain" href="${link(shift(month, -1))}" aria-label="Monat davor">${icon('back')}</a><b>${monthName(month)}</b><a class="pk-btn pk-btn--plain" href="${link(shift(month, 1))}" aria-label="Monat danach">${icon('arrow-right')}</a></nav>`;
const print = html`<button type="button" class="pk-btn" data-print>${icon('download')} Drucken oder als PDF</button>`;

/** The report for a customer: looked at first, then printed or saved, and sent by a person. */
export async function customerMonth(page, { params, query, title }) {
  const month = query.get('month') || usual(), d = await api('GET', `/customers/${params[0]}/month?month=${month}`), m = d.month, cu = m.customer, q = m.quota;
  title(`Monatsbericht ${cu.name} ${month}`); // the name of the PDF
  const done = m.tickets.filter((t) => t.done), open = m.tickets.filter((t) => !t.done), date = (v) => day(c.isoDay(new Date(v * 1000)));
  const times = (t) => t.times.length ? html`<tr class="tk-monthtimes"><td></td><td colspan="3">${t.times.map((x) => html`<div><span class="tk-num">${day(x.day).slice(0, 6)}</span> ${x.note || x.service}, ${x.user}, ${hours(x.minutes)}${x.charged ? '' : ' (nicht berechnet)'}</div>`)}</td></tr>` : '';
  const table = (list, head, last) => html`<table><thead><tr><th>Nummer</th><th>Anliegen</th><th>${head}</th><th class="tk-right">Zeit</th></tr></thead><tbody>${list.map((t) => html`<tr><td class="tk-num">${t.number}</td><td>${t.title}</td><td>${last(t)}</td><td class="tk-right">${t.minutes ? hours(t.minutes) : '–'}</td></tr>${times(t)}`)}</tbody></table>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/customers/${params[0]}">${icon('back')} ${cu.name}</a><h1>Monatsbericht</h1><p>Schau ihn durch, speichere ihn als PDF und schick ihn dem Kunden</p></div><div class="pk-actions">${print}</div></div>
    <section class="pk-panel tk-noprint tk-monthbar">${steps(month, (v) => `/customers/${params[0]}/month?month=${v}`)}<div class="pk-actions"><label class="pk-check"><input type="checkbox" name="times" checked><span>Zeiten einzeln</span></label><label class="pk-check"><input type="checkbox" name="open" checked><span>Offene Anliegen</span></label></div></section>
    ${m.hidden ? html`<div class="pk-note pk-note--yellow tk-noprint"><div><b>${m.hidden === 1 ? 'Ein Ticket fehlt' : `${m.hidden} Tickets fehlen`} hier</b>${m.hidden === 1 ? 'Es ist' : 'Sie sind'} vor dem Kunden verborgen${m.hidden_time ? `, zusammen ${hours(m.hidden_time)}` : ''}.${q && m.hidden_time ? ' Im Kontingent ist die Zeit enthalten.' : ''}</div></div>` : ''}
    <article class="tk-paper"><header><div><h1>Monatsbericht</h1><p>${monthName(month)}</p></div><div><b>${d.company}</b><p class="tk-text">${d.company_address}</p><p class="tk-text">${d.company_contact}</p></div></header>
      <p><b>${cu.name}</b><br>${cu.street}${cu.street ? html`<br>` : ''}${cu.zip} ${cu.city}</p>
      <h2>Auf einen Blick</h2><table><tbody><tr><td>Neue Anliegen</td><td class="tk-right">${m.new}</td></tr><tr><td>Erledigt</td><td class="tk-right">${m.done}</td></tr><tr><td>Gearbeitet</td><td class="tk-right">${hours(m.worked)}</td></tr>
        ${m.free ? html`<tr><td>Davon nicht berechnet</td><td class="tk-right">${hours(m.free)}</td></tr>` : ''}${q ? html`<tr><td>Kontingent verbraucht, ${day(q.from)} bis ${day(q.to)}</td><td class="tk-right">${hours(q.used)} von ${hours(q.minutes)}</td></tr>` : ''}</tbody></table>
      ${done.length ? html`<h2>Erledigt</h2>${table(done, 'Erledigt am', (t) => date(t.done))}` : ''}
      ${open.length ? html`<div data-open><h2>Noch offen</h2>${table(open, 'Stand', (t) => c.nameIn(c.statuses, t.status))}</div>` : ''}
      ${m.tickets.length ? '' : html`<p>In diesem Monat gab es keine Anliegen und keine Arbeiten.</p>`}</article>`;
  page.querySelector('[data-print]').addEventListener('click', () => window.print());
  page.querySelector('.tk-monthbar').addEventListener('change', (e) => {
    if (e.target.name === 'times') page.querySelectorAll('.tk-monthtimes').forEach((r) => { r.hidden = !e.target.checked; });
    else if (page.querySelector('[data-open]')) page.querySelector('[data-open]').hidden = !e.target.checked;
  });
}

const signed = (m) => html`<b class="${m < 0 ? 'tk-bad' : ''}">${m > 0 ? '+' : m < 0 ? '−' : ''}${hours(Math.abs(m))}</b>`;
const kinds = { vacation: 'Urlaub', training: 'Schulung', away: 'Abwesend' };

/** Working hours of a month against what was agreed. */
export async function monthHours(page, { query }) {
  const month = query.get('month') || usual(), list = await api('GET', `/month-hours?month=${month}`), all = can('judge'), now = month === iso(new Date());
  const awayText = (m) => Object.entries(m.away).map(([k, n]) => `${n} ${n === 1 ? 'Tag' : 'Tage'} ${kinds[k]}`).join(', ');
  const days = (m) => html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Tag</th><th>Von – bis</th><th class="pk-table__num">Soll</th><th class="pk-table__num">Gearbeitet</th><th class="pk-table__num">Mehr oder weniger</th></tr></thead><tbody>${m.days.filter((d) => d.target || d.worked || d.off).map((d) => html`<tr class="${d.counts ? '' : 'pk-table__off'}"><td><a class="pk-link" href="/calendar?week=${d.day}&amp;user=${m.user_id}">${c.weekday(d.day).slice(0, 2)}, ${day(d.day).slice(0, 6)}</a>${d.off ? html`<small>${d.off}</small>` : ''}</td>
    <td data-label="Von – bis" class="tk-num">${d.first ? `${d.first}–${d.last}` : '–'}</td><td data-label="Soll" class="pk-table__num">${d.target ? hours(d.target) : '–'}</td><td data-label="Gearbeitet" class="pk-table__num">${d.worked ? hours(d.worked) : '–'}</td><td data-label="Mehr oder weniger" class="pk-table__num">${d.counts && (d.target || d.worked) ? signed(d.worked - d.target) : '–'}</td></tr>`)}</tbody></table></div>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/times">${icon('back')} Zeiten</a><h1>Arbeitszeit im Monat</h1><p>${all ? 'Alle Mitarbeiter' : 'Deine Stunden'}, ${monthName(month)}</p></div><div class="pk-actions"><a class="pk-btn pk-btn--plain" href="/api/month-hours.csv?month=${month}" download>${icon('download')} Als CSV</a>${print}</div></div>
    <section class="pk-panel tk-noprint tk-monthbar">${steps(month, (v) => `/times/month?month=${v}`)}${now ? html`<span class="pk-muted">Gezählt ist bis gestern</span>` : ''}</section>
    <h1 class="tk-printonly">Arbeitszeit ${monthName(month)}${state.settings.company ? `, ${state.settings.company}` : ''}</h1>
    ${list.length ? list.map((m) => html`<details class="pk-panel pk-panel--flush tk-fold tk-person"${list.length === 1 ? html` open` : ''}><summary class="pk-panel__head"><h2 class="pk-panel__title">${m.user}</h2>
        <span class="tk-personsum">${m.set ? html`<span>${hours(m.worked)} von ${hours(m.target)}</span>${signed(m.balance)}` : html`<span>${hours(m.worked)}</span><span class="pk-badge pk-badge--yellow">Keine Arbeitszeiten</span>`}</span>${icon('chevron-down')}</summary>
        <div class="pk-panel__foot"><span>${[now && m.set ? `Der ganze Monat hat ${hours(m.whole)}` : '', awayText(m), m.gap ? `${hours(m.gap)} Arbeitszeit ohne Eintrag` : ''].filter(Boolean).join(' · ') || 'Nichts Besonderes'}</span></div>${days(m)}</details>`) : c.empty('clock', 'Keine Zeiten', 'In diesem Monat hat niemand etwas eingetragen.')}
    <p class="pk-help">Gearbeitet: Zeiten auf Tickets und „Zeit ohne Ticket“, die als Arbeitszeit zählt. Das Soll kommt aus den Arbeitszeiten, ohne Feiertage und Abwesenheiten.</p>`;
  const folds = [...page.querySelectorAll('.tk-person')];
  page.querySelector('[data-print]').addEventListener('click', () => { const shut = folds.filter((f) => !f.open); shut.forEach((f) => { f.open = true; }); window.print(); shut.forEach((f) => { f.open = false; }); });
}
