// The trash: deleted tickets that can still be brought back.
import * as c from './core.js';
import { go, reload } from './tickets.js';
const { html, icon, api, when, toast, oops } = c;

export async function trash(page) {
  const list = await api('GET', '/trash');
  page.innerHTML = html`<div class="pk-pagehead"><div><a class="pk-back" href="/tickets">${icon('back')} Tickets</a><h1>Papierkorb</h1><p>Gelöschte Tickets lassen sich 30 Tage lang zurückholen</p></div>
      <div class="pk-actions">${list.length ? html`<button type="button" class="pk-btn pk-btn--plain" data-act="empty">${icon('trash')} Papierkorb leeren</button>` : ''}</div></div>
    <section class="pk-panel pk-panel--flush">${list.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Ticket</th><th>Kunde</th><th>Gelöscht</th><th>Endgültig weg am</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((t) => html`<tr><td><b>${t.title}</b><small>${t.number}</small></td><td data-label="Kunde">${t.customer || html`<span class="pk-muted">Keiner</span>`}</td><td data-label="Gelöscht">${when(t.deleted)}<small>${t.author}</small></td><td data-label="Endgültig weg am">${when(t.until).split(',')[0]}</td>
        <td><span class="pk-actions tk-do"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="restore" data-id="${t.id}" aria-label="${t.number} zurückholen">Zurückholen</button><button type="button" class="pk-iconbtn pk-iconbtn--red" data-act="purge" data-id="${t.id}" aria-label="${t.number} endgültig löschen" data-pk-tip="Endgültig löschen">${icon('trash')}</button></span></td></tr>`)}</tbody></table></div>`
    : c.empty('trash', 'Der Papierkorb ist leer', 'Gelöschte Tickets landen hier, mit Zeiten, Dateien und Verlauf.')}</section>`;
  const sure = (title, text) => window.pk95ui.confirm({ title, text, button: 'Endgültig löschen' });
  const actions = {
    restore: async (t) => { await api('POST', `/trash/${t.id}/restore`); toast(`${t.number} ist wieder da.`); go(`/tickets/${t.id}`); },
    purge: async (t) => { if (!await sure(`${t.number} endgültig löschen?`, 'Zeiten, Dateien, Verlauf und Berichte sind danach weg. Das lässt sich nicht rückgängig machen.')) return; await api('DELETE', `/trash/${t.id}`); toast('Endgültig gelöscht.'); reload(); },
    empty: async () => { if (!await sure('Papierkorb leeren?', list.length === 1 ? 'Ein Ticket ist danach endgültig weg.' : `${list.length} Tickets sind danach endgültig weg.`)) return; await api('DELETE', '/trash'); toast('Papierkorb geleert.'); reload(); },
  };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b) return;
    b.disabled = true;
    try { await actions[b.dataset.act](list.find((t) => String(t.id) === b.dataset.id)); } catch (error) { oops(error); } finally { b.disabled = false; }
  });
}
