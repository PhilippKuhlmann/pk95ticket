// Whom to talk to at a customer: any number of persons, one of them in each ticket.
import * as c from './core.js';
const { html, icon, api, can, field, input, dialog, toast } = c;

export const personsOf = (customer) => api('GET', `/customers/${customer}/persons`);
export const callLink = (phone) => `tel:${phone.replace(/[^\d+]/g, '')}`;

/** Adds a person to a customer, or changes one. Resolves to what was typed, or to nothing. */
export async function editPerson(customer, p, preset = {}) {
  const v = p || preset;
  let saved;
  await dialog({
    title: p ? p.name : 'Neuer Ansprechpartner', button: p ? 'Speichern' : 'Hinzufügen',
    body: html`${field('Name', input('name', v.name, { required: true, maxlength: 200 }), { required: true })}${field('Aufgabe', input('role', v.role, { maxlength: 100, placeholder: 'zum Beispiel Lagerleitung' }))}
      ${field('Telefon', input('phone', v.phone, { type: 'tel', maxlength: 60 }))}${field('E-Mail', input('email', v.email, { type: 'email' }), { help: 'E-Mails von dieser Adresse gehören dann zu diesem Kunden.' })}`,
    ready: (el) => el.querySelector('[name=name]').focus(),
    save: async (f) => { await api(p ? 'PUT' : 'POST', p ? `/persons/${p.id}` : `/customers/${customer}/persons`, f); toast(p ? 'Gespeichert.' : 'Hinzugefügt.'); saved = f; },
  });
  return saved;
}

const same = (a, b) => (a || '').trim().toLowerCase() === (b || '').trim().toLowerCase();
/** The one a ticket names now, if we know them. */
export const personIn = (list, t) => list.find((p) => same(p.name, t.contact) && same(p.email, t.email)) || (t.contact ? list.find((p) => same(p.name, t.contact)) : t.email ? list.find((p) => same(p.email, t.email)) : list[0]);

/** The name above the ways to reach somebody: a click offers the others. now is the one in the ticket. */
export const personMenu = (list, name, now) => html`<details class="pk-menu tk-persons"><summary aria-label="Ansprechpartner wechseln, jetzt ${name}"><span class="pk-panel__title">${name}</span>${icon('chevron-down')}</summary><div class="pk-menu__box">
  ${list.map((p, i) => html`<button type="button" data-act="person" data-id="${i}"${p === now ? html` aria-current="true"` : ''}><span><b>${p.name || p.email || p.phone}</b><small>${[p.role, p.phone || p.email].filter(Boolean).join(' · ')}</small></span>${p === now ? icon('check') : ''}</button>`)}${list.length ? html`<hr>` : ''}
  ${now ? '' : html`<button type="button" data-act="keepperson">${icon('user')} ${name} beim Kunden speichern</button>`}<button type="button" data-act="newperson">${icon('plus')} Neuer Ansprechpartner</button></div></details>`;

/** All persons on the page of a customer. */
export const personList = (list) => list.map((p) => html`<div class="tk-service__head"><div><b>${p.name || 'Zentrale'}</b>${p.source === 'main' && list.length > 1 ? html` <span class="pk-badge">Haupt</span>` : p.source === 'portal' ? html` <span class="pk-badge pk-badge--blue">Portal</span>` : ''}${p.role ? html`<small>${p.role}</small>` : ''}
    ${p.phone ? html`<div><a class="pk-link" href="${callLink(p.phone)}">${p.phone}</a></div>` : ''}${p.email ? html`<a class="pk-link" href="mailto:${encodeURIComponent(p.email).replace('%40', '@')}">${p.email}</a>` : ''}</div>
  ${can('catalog') && p.source !== 'portal' ? html`<div class="pk-actions"><button type="button" class="pk-iconbtn" data-person="${p.source === 'main' ? 'main' : p.id}" aria-label="${p.name} bearbeiten" data-pk-tip="Bearbeiten">${icon('pencil')}</button>${p.source === 'main' ? '' : html`<button type="button" class="pk-iconbtn pk-iconbtn--red" data-person-drop="${p.id}" aria-label="${p.name} entfernen" data-pk-tip="Entfernen">${icon('trash')}</button>`}</div>` : ''}</div>`);
