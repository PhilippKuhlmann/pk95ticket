// Addressing colleagues in a note with @Name, and the bell that tells them.
import * as c from './core.js';
const { html, icon, api, state, when } = c;

let list = [];
export const mentions = () => list;

/** Shows how many notes wait for the user; new ones are said once. */
export function setMentions(now) {
  const known = new Set(list.map((m) => m.id)), first = !document.getElementById('bell')?.dataset.ready;
  const fresh = now.filter((m) => !known.has(m.id));
  list = now;
  const el = document.getElementById('bell');
  if (!el) return;
  el.dataset.ready = 'ja';
  el.hidden = !list.length;
  el.querySelector('.pk-count').textContent = list.length;
  if (!el.open) el.querySelector('.pk-menu__box').innerHTML = html`<p>Kollegen haben dich erwähnt</p>${list.slice(0, 8).map((m) => html`<a href="/tickets/${m.ticket_id}"><span><b>${m.author}</b> in ${m.number}<small>${m.text.length > 90 ? `${m.text.slice(0, 90)} …` : m.text}</small></span></a>`)}<hr><button type="button" data-seen-all>${icon('check')} Alle als gelesen</button>`;
  if (!first && fresh.length) window.pk95ui.toast('info', `${fresh[0].author} hat dich in ${fresh[0].number} erwähnt.`);
}
/** Marks the notes of a ticket as seen, 0 = all. */
export async function seen(ticket) {
  if (ticket && !list.some((m) => m.ticket_id === ticket)) return;
  await api('POST', '/mentions/seen', { ticket });
  setMentions(ticket ? list.filter((m) => m.ticket_id !== ticket) : []);
}
document.addEventListener('click', (e) => {
  if (!e.target.closest('[data-seen-all]')) return;
  document.getElementById('bell').open = false;
  seen(0).then(() => document.dispatchEvent(new Event('tk-reload'))).catch(c.oops);
});

/** A list of notes in which the user is addressed. */
export const mentionList = (all) => html`<ul class="pk-list">${all.map((m) => html`<li><time>${when(m.created)}</time><div><a class="pk-link" href="/tickets/${m.ticket_id}">${m.title}</a><small>${m.number} · ${m.author}</small><p class="tk-text">${m.text}</p></div></li>`)}</ul>`;

const plain = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** A note with the people addressed in it marked. */
export function withNames(text, users) {
  const names = users.flatMap((u) => [u.name, u.login, u.name.split(' ')[0]]).filter(Boolean).sort((a, b) => b.length - a.length);
  if (!names.length || !text.includes('@')) return text;
  return text.split(new RegExp(`((?<![\\p{L}\\d])@(?:${names.map(plain).join('|')})(?![\\p{L}\\d]))`, 'giu')).map((p, i) => i % 2 ? html`<b class="tk-at">${p}</b>` : p);
}

/** Offers the colleagues while somebody types @ in el. */
export function offerNames(el, users) {
  const others = users.filter((u) => u.active && u.id !== state.user.id);
  if (!others.length) return;
  const box = document.createElement('div');
  box.className = 'pk-actions tk-names';
  box.hidden = true;
  el.after(box);
  let from = -1;
  const draw = () => {
    const before = el.value.slice(0, el.selectionStart), m = before.match(/(^|[^\p{L}\d])@([\p{L}\d .-]{0,30})$/u);
    const typed = m?.[2].toLowerCase();
    const found = m ? others.filter((u) => u.name.toLowerCase().startsWith(typed) || u.login.toLowerCase().startsWith(typed) || u.name.toLowerCase().split(' ').some((w) => typed && w.startsWith(typed))) : [];
    from = m ? before.length - m[2].length - 1 : -1;
    box.hidden = !found.length;
    box.innerHTML = html`${found.slice(0, 6).map((u) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-name="${u.name}">${u.name}</button>`)}`;
  };
  const put = (name) => {
    const at = el.selectionStart, value = `${el.value.slice(0, from)}@${name} `;
    el.value = value + el.value.slice(at);
    el.setSelectionRange(value.length, value.length);
    box.hidden = true;
    el.focus();
  };
  el.addEventListener('input', draw);
  el.addEventListener('keydown', (e) => {
    if (box.hidden) return;
    if (e.key === 'Escape') { box.hidden = true; e.stopPropagation(); }
    if ((e.key === 'Enter' || e.key === 'Tab') && !e.shiftKey && el.value[el.selectionStart - 1] !== ' ') { e.preventDefault(); put(box.firstElementChild.dataset.name); }
  });
  box.addEventListener('mousedown', (e) => e.preventDefault()); // the place in the text stays
  box.addEventListener('click', (e) => { const b = e.target.closest('[data-name]'); if (b) put(b.dataset.name); });
}
