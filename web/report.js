// The work report: preview, signature and the signed copy.
import * as c from './core.js';
import { go } from './tickets.js';
const { html, icon, api, field, input, day, hours, amount, euro } = c;

function paper(r, signed) {
  const times = r.positions.flatMap((p) => p.times.map((x) => ({ ...x, service: p.name, charged: x.billable && p.billable }))).sort((a, b) => (a.day + a.start).localeCompare(b.day + b.start));
  const flat = r.positions.filter((p) => p.unit === 'flat');
  const cu = r.customer;
  return html`<article class="tk-paper"><header><div><h1>Arbeitsbericht ${r.number}</h1><p>${signed ? c.when(signed.created) : day(c.isoDay(new Date()))}</p></div>
      <div><b>${r.company}</b><p class="tk-text">${r.company_address}</p><p class="tk-text">${r.company_contact}</p></div></header>
    ${cu ? html`<p><b>${cu.name}</b><br>${cu.street}${cu.street ? html`<br>` : ''}${cu.zip} ${cu.city}</p>` : ''}${r.contact ? html`<p>Ansprechpartner: ${r.contact}</p>` : ''}
    <h2>${r.title}</h2><p class="tk-text">${r.description}</p>
    ${times.length ? html`<h2>Arbeitszeiten</h2><table class="tk-times-table"><thead><tr><th>Datum</th><th>Zeit</th><th>Techniker</th><th>Arbeit</th><th class="tk-right">Dauer</th></tr></thead><tbody>${times.map((x) => html`<tr><td class="tk-num">${day(x.day)}</td><td class="tk-num">${x.start}–${c.endOf(x.start, x.minutes)}</td><td>${x.user}</td><td>${x.service}${x.note ? html`<br>${x.note}` : ''}${x.charged ? '' : html`<br>(nicht berechnet)`}</td><td class="tk-right">${hours(x.minutes)}</td></tr>`)}</tbody></table>` : ''}
    ${r.materials.length || flat.length ? html`<h2>Material und Pauschalen</h2><table><thead><tr><th>Bezeichnung</th><th class="tk-right">Menge</th></tr></thead><tbody>${flat.map((p) => html`<tr><td>${p.name}${p.note ? html`<br>${p.note}` : ''}</td><td class="tk-right">${amount(p.quantity)}</td></tr>`)}
      ${r.materials.map((m) => html`<tr><td>${m.number ? m.number + ' ' : ''}${m.name}${m.note ? html`<br>${m.note}` : ''}</td><td class="tk-right">${amount(m.quantity)} ${m.unit}</td></tr>`)}</tbody></table>` : ''}
    ${r.bill.lines.length ? html`<h2>Berechnet</h2><table><tbody>${r.bill.lines.map((l) => html`<tr><td>${l.name}</td><td class="tk-right">${l.kind === 'hour' ? hours(l.billed) : `${amount(l.quantity)} ${l.unit}`}</td>${r.prices ? html`<td class="tk-right">${euro(l.amount)}</td>` : ''}</tr>`)}
      ${r.prices ? html`<tr><td>Netto</td><td></td><td class="tk-right">${euro(r.bill.net)}</td></tr><tr><td>${(r.bill.vat_rate / 100).toLocaleString('de-DE')} % MwSt.</td><td></td><td class="tk-right">${euro(r.bill.vat)}</td></tr><tr><td><b>Gesamt</b></td><td></td><td class="tk-right"><b>${euro(r.bill.gross)}</b></td></tr>` : ''}</tbody></table>` : ''}
    ${signed ? html`<div class="tk-signature"><img src="data:image/png;base64,${signed.signature}" alt="Unterschrift"><p>${signed.signer}, ${c.when(signed.created)}</p></div>` : ''}</article>`;
}
const print = html`<button type="button" class="pk-btn pk-btn--plain" data-print>${icon('download')} Drucken oder als PDF</button>`;

export async function preview(page, { params }) {
  const r = await api('GET', `/tickets/${params[0]}/report`);
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/tickets/${params[0]}">${icon('back')} ${r.number}</a><h1>Arbeitsbericht</h1><p>Zeig ihn dem Kunden und lass ihn unten unterschreiben.</p></div><div class="pk-actions">${print}</div></div>
    ${paper(r)}<section class="pk-panel tk-noprint" style="max-width: 860px"><div class="pk-panel__head"><h2 class="pk-panel__title">Unterschrift des Kunden</h2></div><form class="pk-stack">
      ${field('Name', input('signer', r.contact, { required: true, autocomplete: 'off' }), { required: true })}
      <div class="pk-field"><span class="pk-label pk-label--required">Unterschrift</span><canvas class="tk-pad" aria-label="Feld für die Unterschrift"></canvas></div>
      <div class="pk-actions pk-actions--end"><button type="button" class="pk-btn pk-btn--plain" data-clear>Neu zeichnen</button><button type="submit" class="pk-btn">Unterschrift speichern</button></div></form></section>`;
  page.querySelector('[data-print]').addEventListener('click', () => window.print());
  const pad = page.querySelector('canvas'), pen = pad.getContext('2d');
  let drawn = 0, last = null;
  const size = () => { // a new size clears the canvas, so only while nothing is drawn
    if (drawn || !pad.clientWidth) return;
    const scale = Math.min(window.devicePixelRatio || 1, 2);
    pad.width = pad.clientWidth * scale; pad.height = pad.clientHeight * scale;
    pen.setTransform(scale, 0, 0, scale, 0, 0);
    Object.assign(pen, { lineWidth: 2.2, lineCap: 'round', lineJoin: 'round', strokeStyle: '#111827' });
  };
  new ResizeObserver(size).observe(pad);
  pad.addEventListener('pointerdown', (e) => { size(); pad.setPointerCapture(e.pointerId); last = [e.offsetX, e.offsetY]; });
  pad.addEventListener('pointermove', (e) => {
    if (!last) return;
    pen.beginPath(); pen.moveTo(...last); pen.lineTo(e.offsetX, e.offsetY); pen.stroke();
    drawn += Math.hypot(e.offsetX - last[0], e.offsetY - last[1]);
    last = [e.offsetX, e.offsetY];
  });
  for (const name of ['pointerup', 'pointercancel']) pad.addEventListener(name, () => { last = null; });
  page.querySelector('[data-clear]').addEventListener('click', () => { drawn = 0; size(); pen.clearRect(0, 0, pad.width, pad.height); });
  c.onSubmit(page.querySelector('form'), async (f) => {
    if (drawn < 40) throw new c.Problem('Bitte im Feld unterschreiben.');
    const { id } = await api('POST', `/tickets/${params[0]}/reports`, { signer: f.signer, signature: pad.toDataURL('image/png') });
    c.toast('Unterschrift gespeichert.');
    go(`/reports/${id}`);
  });
}

export async function signed(page, { params }) {
  const r = await api('GET', `/reports/${params[0]}`);
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/tickets/${r.ticket_id}">${icon('back')} ${r.data.number}</a><h1>Arbeitsbericht <span class="pk-badge pk-badge--green">Unterschrieben</span></h1><p>So, wie er unterschrieben wurde. Spätere Änderungen am Ticket stehen hier nicht.</p></div><div class="pk-actions">${print}</div></div>${paper(r.data, r)}`;
  page.querySelector('[data-print]').addEventListener('click', () => window.print());
}
