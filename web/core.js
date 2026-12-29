// What all pages share: safe HTML, formats, the API, forms and dialogs.

class Safe { constructor(text) { this.text = text; } toString() { return this.text; } }
const escapes = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
const part = (v) => v instanceof Safe ? v.text : Array.isArray(v) ? v.map(part).join('') : v === null || v === undefined ? '' : String(v).replace(/[&<>"']/g, (c) => escapes[c]);
/** html`…` escapes every value that is not html`…` itself. */
export const html = (strings, ...values) => new Safe(strings.reduce((all, s, i) => all + part(values[i - 1]) + s));

// Symbols the design package does not have, in its style.
const own = {
  phone: 'M2.25 6.75c0 8.284 6.716 15 15 15h2.25a2.25 2.25 0 002.25-2.25v-1.372c0-.516-.351-.966-.852-1.091l-4.423-1.106c-.44-.11-.902.055-1.173.417l-.97 1.293c-.282.376-.769.542-1.21.38a12.035 12.035 0 01-7.143-7.143c-.162-.441.004-.928.38-1.21l1.293-.97c.363-.271.527-.734.417-1.173L6.963 3.102a1.125 1.125 0 00-1.091-.852H4.5A2.25 2.25 0 002.25 4.5v2.25z',
  bell: 'M14.857 17.082a23.848 23.848 0 005.454-1.31A8.967 8.967 0 0118 9.75V9A6 6 0 006 9v.75a8.967 8.967 0 01-2.312 6.022c1.733.64 3.56 1.085 5.455 1.31m5.714 0a24.255 24.255 0 01-5.714 0m5.714 0a3 3 0 11-5.714 0',
  pause: 'M15.75 5.25v13.5m-7.5-13.5v13.5',
  clip: 'M18.375 12.739l-7.693 7.693a4.5 4.5 0 01-6.364-6.364l10.94-10.94A3 3 0 1119.5 7.372L8.552 18.32m.009-.01l-.01.01m5.699-9.941l-7.81 7.81a1.5 1.5 0 002.112 2.13',
  mail: 'M21.75 6.75v10.5a2.25 2.25 0 01-2.25 2.25h-15a2.25 2.25 0 01-2.25-2.25V6.75m19.5 0A2.25 2.25 0 0019.5 4.5h-15a2.25 2.25 0 00-2.25 2.25m19.5 0v.243a2.25 2.25 0 01-1.07 1.916l-7.5 4.615a2.25 2.25 0 01-2.36 0L3.32 8.91a2.25 2.25 0 01-1.07-1.916V6.75',
  euro: 'M14.25 7.756a4.5 4.5 0 100 8.488M7.5 10.5h5.25m-5.25 3h5.25M21 12a9 9 0 11-18 0 9 9 0 0118 0z',
  chart: 'M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 013 19.875v-6.75zM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 01-1.125-1.125V8.625zM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 01-1.125-1.125V4.125z',
  briefcase: 'M20.25 14.15v4.25c0 1.094-.787 2.036-1.872 2.18-2.087.277-4.216.42-6.378.42s-4.291-.143-6.378-.42c-1.085-.144-1.872-1.086-1.872-2.18v-4.25m16.5 0a2.18 2.18 0 00.75-1.661V8.706c0-1.081-.768-2.015-1.837-2.175a48.114 48.114 0 00-3.413-.387m4.5 8.006c-.194.165-.42.295-.673.38A23.978 23.978 0 0112 15.75c-2.648 0-5.195-.429-7.577-1.22a2.016 2.016 0 01-.673-.38m0 0A2.18 2.18 0 013 12.489V8.706c0-1.081.768-2.015 1.837-2.175a48.111 48.111 0 013.413-.387m7.5 0V5.25A2.25 2.25 0 0013.5 3h-3a2.25 2.25 0 00-2.25 2.25v.894m7.5 0a48.667 48.667 0 00-7.5 0',
};
export const icon = (name) => own[name]
  ? html`<svg class="pk-icon" viewBox="0 0 24 24" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="${own[name]}"/></svg>`
  : html`<svg class="pk-icon" aria-hidden="true"><use href="/ui/icons.svg#${name}"/></svg>`;

// --- formats ---

const euros = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' });
/** Only what the AI costs is money here. */
const euro = (cents) => euros.format(cents / 100);
export const amount = (thousandths) => (thousandths / 1000).toLocaleString('de-DE', { maximumFractionDigits: 3 });
export const plainAmount = (thousandths) => (thousandths / 1000).toLocaleString('de-DE', { maximumFractionDigits: 3, useGrouping: false });
/** Minutes as "1:20 Std." */
export const hours = (minutes) => `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')} Std.`;
const two = (n) => String(n).padStart(2, '0');
export const isoDay = (d) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
export const day = (iso) => iso ? iso.split('-').reverse().join('.') : '';
export const weekday = (iso) => new Date(iso + 'T12:00').toLocaleDateString('de-DE', { weekday: 'long' });
export function when(unix) {
  const d = new Date(unix * 1000), clock = `${two(d.getHours())}:${two(d.getMinutes())}`, today = new Date(), before = new Date();
  before.setDate(before.getDate() - 1);
  return `${isoDay(d) === isoDay(today) ? 'Heute' : isoDay(d) === isoDay(before) ? 'Gestern' : day(isoDay(d))}, ${clock}`;
}
export function endOf(start, minutes) {
  const [h, m] = start.split(':').map(Number), end = (h * 60 + m + minutes) % 1440;
  return `${two(Math.floor(end / 60))}:${two(end % 60)}`;
}
/** The end of a recorded time, its pause included. */
export const until = (x) => endOf(x.start, x.minutes + (x.pause || 0));
export const fileSize = (n) => n < 1024 ? `${n} B` : n < 1048576 ? `${Math.round(n / 1024)} KiB` : `${(n / 1048576).toLocaleString('de-DE', { maximumFractionDigits: 1 })} MiB`;

export const intervals = [[1, 'Minutengenau'], [5, '5 Minuten'], [10, '10 Minuten'], [15, '15 Minuten'], [30, '30 Minuten'], [60, 'Volle Stunde']];
export const groupings = [['entry', 'Jede Zeit einzeln'], ['day', 'Je Leistung und Tag'], ['service', 'Je Leistung im Ticket'], ['ticket', 'Gleiche Leistungen im ganzen Ticket']];
export const statuses = [['new', 'Neu'], ['open', 'In Arbeit'], ['waiting', 'Wartet'], ['done', 'Erledigt']];
export const priorities = [['low', 'Niedrig'], ['normal', 'Normal'], ['high', 'Hoch'], ['urgent', 'Dringend']];
export const nameIn = (list, value) => (list.find(([v]) => v === value) || ['', ''])[1];
export const statusBadge = (t) => t.merged_into ? html`<span class="pk-badge">Zusammengeführt</span>` : t.billed ? html`<span class="pk-badge">Übergeben</span>`
  : html`<span class="pk-badge ${{ new: 'pk-badge--blue', open: 'pk-badge--yellow', done: 'pk-badge--green' }[t.status] || ''}">${nameIn(statuses, t.status)}</span>`;
export const priorityBadge = (t) => t.priority === 'urgent' ? html`<span class="pk-badge tk-urgent">Dringend</span>` : t.priority === 'high' ? html`<span class="pk-badge tk-high">Hoch</span>` : '';

/** Billionths of a euro: small sums in cents, so that something is left to read. */
export const cost = (n) => n >= 1e9 ? euro(n / 1e7) : `${(n / 1e7).toLocaleString('de-DE', { minimumFractionDigits: 3, maximumFractionDigits: 3 })} ct`;

// --- API ---

export class Problem extends Error {
  constructor(text, fields = {}, status = 0) { super(text); this.fields = fields; this.status = status; }
}
export const state = { user: null, settings: {}, version: '', demo: false };
/** Whether the signed-in user has one of the rights. The server checks again. */
export const can = (...rights) => !!state.user && (state.user.rights.includes('admin') || rights.some((r) => state.user.rights.includes(r)));
export const isAdmin = () => can('admin');

export async function api(method, path, body) {
  let res;
  const form = body instanceof FormData;
  try {
    res = await fetch('/api' + path, {
      method, headers: { 'X-PK95': '1', ...(body && !form ? { 'Content-Type': 'application/json' } : {}) },
      body: form ? body : body ? JSON.stringify(body) : undefined,
    });
  } catch {
    window.pk95ui?.checkConnection();
    throw new Problem(state.formal ? 'Das Portal ist gerade nicht erreichbar. Ihre Eingaben sind noch da.' : 'PK95 Ticket ist nicht erreichbar. Deine Eingaben sind noch da.');
  }
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && state.user) {
    // signed out in the meantime; the dialog with its input stays until the page is loaded anew
    throw new Problem('Du bist nicht mehr angemeldet. Lade die Seite neu, um dich anzumelden.', {}, 401);
  }
  if (!res.ok) throw new Problem(data.error || `Der Server antwortet mit Fehler ${res.status}.`, data.fields, res.status);
  return data;
}
export const toast = (text) => window.pk95ui.toast('success', text);
export const oops = (error) => { if (!(error instanceof Problem)) console.error(error); window.pk95ui.toast('error', error instanceof Problem ? error.message : 'Da ist etwas schiefgegangen.'); };

// --- forms ---

let fieldCount = 0;
/** A labelled control. control is a function that gets the id. */
export function field(label, control, { required, help, wide } = {}) {
  const id = `f${++fieldCount}`;
  return html`<div class="pk-field ${wide ? 'pk-form__wide' : ''}"><label class="pk-label ${required ? 'pk-label--required' : ''}" for="${id}">${label}</label>${control(id)}${help ? html`<span class="pk-help">${help}</span>` : ''}</div>`;
}
const attributes = (attrs) => Object.entries(attrs).filter(([, v]) => v !== false && v !== undefined && v !== null)
  .map(([k, v]) => v === true ? html` ${k}` : html` ${k}="${v}"`);
export const input = (name, value = '', attrs = {}) => (id) => html`<input class="pk-input" id="${id}" name="${name}" value="${value}"${attributes(attrs)}>`;
export const area = (name, value = '', attrs = {}) => (id) => html`<textarea class="pk-input" id="${id}" name="${name}"${attributes(attrs)}>
${value}</textarea>`;
export const options = (list, value) => list.map(([v, label, hint]) => html`<option value="${v}"${String(v) === String(value ?? '') ? html` selected` : ''}${hint ? html` data-hint="${hint}"` : ''}>${label}</option>`);
export const select = (name, list, value, attrs = {}) => (id) => html`<select class="pk-input" id="${id}" name="${name}"${attributes(attrs)}>${options(list, value)}</select>`;
export const check = (name, label, on, help) => html`<label class="pk-check pk-form__wide"><input type="checkbox" name="${name}"${on ? html` checked` : ''}><span>${label}${help ? html`<small>${help}</small>` : ''}</span></label>`;

/** All values of a form: checkboxes as true or false, everything else as text. */
export function values(form) {
  const out = {};
  for (const el of form.elements) if (el.name && !el.disabled) out[el.name] = el.type === 'checkbox' ? el.checked : el.value.trim();
  return out;
}
/** "1.234,50" as 123450 with digits 2; throws a Problem for the field. */
export function decimal(text, digits, name) {
  let s = String(text).replace(/[\s€]/g, '');
  if (s.includes(',')) s = s.replace(/\./g, '').replace(',', '.');
  if (!/^\d+(\.\d*)?$/.test(s) || (s.split('.')[1] || '').length > digits) throw new Problem('Bitte prüfe die Eingaben.', { [name]: `Bitte eine Zahl mit höchstens ${digits} Nachkommastellen eingeben.` });
  return Math.round(Number(s) * 10 ** digits);
}

/** Minutes as hours to type in: 90 is "1,5", 0 is empty. */
export const plainHours = (minutes) => minutes ? (minutes / 60).toLocaleString('de-DE', { maximumFractionDigits: 2, useGrouping: false }) : '';
/** The reverse; empty is 0. */
export const minutesOf = (text, name) => text.trim() ? Math.round(decimal(text, 2, name) * 60 / 100) : 0;

// What the server found wrong must not block the next try: it may be about another button, or true no more.
const told = new WeakSet();
window.addEventListener('click', (e) => {
  const form = e.target.closest?.('button')?.form;
  if (form) for (const el of form.elements) if (told.has(el)) { told.delete(el); el.setCustomValidity(''); el.dispatchEvent(new Event('input', { bubbles: true })); }
}, true);
// An error from the server goes away as soon as its field changes, before the package looks at it.
for (const name of ['input', 'change']) window.addEventListener(name, (e) => e.target.setCustomValidity?.(''), true);

/** Shows a Problem at its fields, the rest as a note on top. */
export function showProblem(form, error) {
  form.querySelector('[data-note]')?.remove();
  let shown = false;
  for (const [name, text] of Object.entries(error.fields || {})) {
    const el = form.elements[name];
    if (!el || !el.willValidate) continue;
    el.setCustomValidity(text);
    told.add(el);
    el.checkValidity();
    shown = true;
  }
  if (shown) return;
  if (!(error instanceof Problem)) console.error(error);
  const text = Object.values(error.fields || {})[0] || (error instanceof Problem ? error.message : 'Da ist etwas schiefgegangen.');
  const top = form.querySelector('.pk-dialog__body') || form;
  top.insertAdjacentHTML('afterbegin', html`<div class="pk-note pk-note--red pk-form__wide" role="alert" data-note><div>${text}</div></div>`);
  top.firstElementChild.scrollIntoView({ block: 'nearest' });
}

/** Runs save on submit, with the button locked meanwhile. */
export function onSubmit(form, save) {
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const button = e.submitter || form.querySelector('[type=submit]');
    if (button.disabled) return;
    button.disabled = true;
    try { form.querySelector('[data-note]')?.remove(); await save(values(form), button); } catch (error) { showProblem(form, error); } finally { button.disabled = false; }
  });
}

/** Opens a form dialog. save(values) throws a Problem to keep it open. Resolves to what save returns. */
export function dialog({ title, body, button = 'Speichern', wide, save, ready }) {
  return new Promise((resolve) => {
    const el = document.createElement('dialog');
    el.className = 'pk-dialog' + (wide ? ' pk-dialog--wide' : '');
    el.setAttribute('aria-label', title);
    el.innerHTML = html`<div class="pk-dialog__head"><h2 class="pk-dialog__title">${title}</h2><button type="button" class="pk-iconbtn" data-pk-close aria-label="Schließen">${icon('x')}</button></div>
      <form><div class="pk-dialog__body"><div class="pk-form">${body}</div></div>
      <div class="pk-dialog__foot"><button type="button" class="pk-btn pk-btn--plain" data-pk-close>${save ? 'Abbrechen' : 'Schließen'}</button>${save ? html`<button type="submit" class="pk-btn">${button}</button>` : ''}</div></form>`;
    let result;
    el.addEventListener('close', () => { el.remove(); resolve(result); });
    if (save) onSubmit(el.querySelector('form'), async (v) => { result = await save(v, el) ?? true; el.close(); });
    document.body.append(el);
    el.showModal();
    ready?.(el);
  });
}

export const empty = (name, title, text, action = '') => html`<div class="pk-pad"><div class="pk-empty">${icon(name)}<div><b>${title}</b><p>${text}</p></div>${action}</div></div>`;
export const later = (run, wait = 250) => { let timer; return (...args) => { clearTimeout(timer); timer = setTimeout(() => run(...args), wait); }; };
