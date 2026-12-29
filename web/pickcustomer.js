// Choosing a customer: a window to type in, for there may be hundreds. It takes the place of the list of every
// <select> with the name customer or customer_id; the value stays in there, so the forms know nothing of it.
import * as c from './core.js';
import { editCustomer } from './pages.js';
const { html, icon, api, can, dialog, oops } = c;

const button = '.pk-combo:has(> select:is([name=customer], [name=customer_id])) > .pk-combo__button';

async function pick(select, typed = '') {
  const known = new Map([...select.options].map((o) => [o.value, o.textContent])), filter = !!select.closest('.pk-filters');
  const none = [...select.options].filter((o) => (o.value === '' && !select.required && select.selectedOptions[0] !== o) || (o.value === '0' && !o.selected));
  let chosen, rows = [], at = 0, asked = 0;
  await dialog({
    title: 'Kunde wählen',
    body: html`<div class="pk-form__wide pk-stack tk-pickcustomer"><label class="pk-search">${icon('search')}<span class="pk-sr">Kunde suchen</span><input class="pk-input" type="search" autocomplete="off" spellcheck="false" placeholder="Name, Nummer, Ort oder Ansprechpartner" value="${typed}" role="combobox" aria-expanded="true" aria-controls="tk-customers"></label>
      <p class="pk-muted" data-hint></p><ul class="tk-results" id="tk-customers" role="listbox" aria-label="Kunden"></ul>${can('catalog') && !filter ? html`<div><button type="button" class="pk-link" data-new>${icon('plus')} Neuen Kunden anlegen</button></div>` : ''}</div>`,
    ready: (el) => {
      const box = el.querySelector('input'), list = el.querySelector('ul'), hint = el.querySelector('[data-hint]');
      const take = (value, name) => { chosen = { value, name }; el.close(); };
      const mark = (to) => {
        at = Math.max(0, Math.min(rows.length - 1, to));
        list.querySelectorAll('[role=option]').forEach((b, i) => { b.setAttribute('aria-selected', String(i === at)); if (i === at) { b.scrollIntoView({ block: 'nearest' }); box.setAttribute('aria-activedescendant', b.id); } });
      };
      const search = async () => {
        const mine = ++asked, q = box.value.trim();
        let found;
        try { found = await api('GET', `/customers/find?q=${encodeURIComponent(q)}`); } catch (error) { oops(error); return; }
        if (mine !== asked) return; // something else was typed meanwhile
        found = found.filter((x) => known.has(String(x.id)));
        rows = [...(q ? [] : none.map((o) => ({ id: o.value, name: o.textContent, plain: true }))), ...(q ? found : found.slice(0, 8))];
        hint.textContent = q ? (found.length ? found.length >= 30 ? 'Die ersten 30. Tipp weiter, um die Auswahl einzugrenzen.' : '' : 'Kein Kunde passt dazu.') : found.length ? 'Zuletzt benutzt' : 'Noch keine Kunden.';
        hint.hidden = !hint.textContent;
        list.hidden = !rows.length;
        list.innerHTML = html`${rows.map((x, i) => html`<li role="presentation"><button type="button" role="option" tabindex="-1" id="tk-customer-${i}" data-row="${i}"><span>${x.plain ? x.name : html`<b>${x.name}</b>`}<small>${[x.city, x.person].filter(Boolean).join(' · ')}</small></span>${String(x.id) === select.value ? html`<span class="pk-badge">Jetzt</span>` : x.number ? html`<small>${x.number}</small>` : ''}</button></li>`)}`;
        mark(0);
      };
      box.addEventListener('input', search);
      box.addEventListener('keydown', (e) => {
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); mark(at + (e.key === 'ArrowDown' ? 1 : -1)); }
        if (e.key === 'Enter') { e.preventDefault(); if (rows[at]) take(String(rows[at].id), rows[at].name); }
      });
      list.addEventListener('click', (e) => { const x = rows[e.target.closest('[data-row]')?.dataset.row]; if (x) take(String(x.id), x.name); });
      el.querySelector('[data-new]')?.addEventListener('click', async () => {
        const made = await editCustomer(null, { name: /\d/.test(box.value) ? '' : box.value.trim() }).catch(oops);
        if (made?.id) { select.append(new Option(made.name, made.id)); take(String(made.id), made.name); }
      });
      box.focus();
      box.setSelectionRange(typed.length, typed.length);
      search();
    },
  });
  if (!chosen || chosen.value === select.value) return;
  select.value = chosen.value;
  for (const kind of ['input', 'change']) select.dispatchEvent(new Event(kind, { bubbles: true }));
}

const open = (e, typed) => {
  const b = e.target.closest?.(button);
  if (!b || b.disabled) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  pick(b.parentElement.querySelector('select'), typed).then(() => b.isConnected && b.focus()).catch(oops);
};
document.addEventListener('click', (e) => open(e), true);
document.addEventListener('keydown', (e) => {
  if (e.metaKey || e.ctrlKey || e.altKey) return;
  if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key)) open(e); else if (e.key.length === 1 && e.key !== ' ') open(e, e.key);
}, true);
