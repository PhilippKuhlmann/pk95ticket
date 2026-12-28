// What comes up often: texts for answers, and what a kind of ticket starts with.
import * as c from './core.js';
import { reload } from './tickets.js';
const { html, icon, api, field, input, area, select, dialog, toast, oops } = c;

const editSnippet = (x) => dialog({
  title: x ? x.name : 'Neuer Textbaustein', button: x ? 'Speichern' : 'Anlegen', wide: true,
  body: html`${field('Name', input('name', x?.name, { required: true, maxlength: 100, placeholder: 'Zum Beispiel: Fernwartung vorbereiten' }), { required: true, wide: true })}
    ${field('Text', area('text', x?.text, { rows: 9, required: true, maxlength: 10000 }), { required: true, wide: true, help: 'Diese Platzhalter füllt das Ticket aus: {Kontakt}, {Kunde}, {Ticket}, {Titel}, {Techniker}, {Firma}. Die Signatur kommt beim Senden von selbst dazu.' })}`,
  save: async (f) => { await api(x ? 'PUT' : 'POST', x ? `/snippets/${x.id}` : '/snippets', f); toast('Gespeichert.'); },
});

async function editTemplate(x) {
  const services = await api('GET', '/services');
  return dialog({
    title: x ? x.name : 'Neue Ticketvorlage', button: x ? 'Speichern' : 'Anlegen', wide: true,
    body: html`${field('Name der Vorlage', input('name', x?.name, { required: true, maxlength: 100, placeholder: 'Zum Beispiel: Neuer Mitarbeiter' }), { required: true, wide: true })}
      ${field('Titel des Tickets', input('title', x?.title, { maxlength: 200 }), { wide: true })}${field('Beschreibung', area('description', x?.description, { rows: 4 }), { wide: true })}
      ${field('Priorität', select('priority', c.priorities, x?.priority || 'normal'))}${field('Leistung', select('service_id', [['0', 'Keine'], ...services.filter((s) => !s.archived || s.id === x?.service_id).map((s) => [s.id, s.name, s.unit === 'hour' ? 'nach Zeit' : 'pauschal'])], x?.service_id || 0))}
      ${field('Checkliste', area('checklist', x?.checklist, { rows: 6, placeholder: 'Ein Punkt je Zeile' }), { wide: true })}`,
    save: async (f) => { await api(x ? 'PUT' : 'POST', x ? `/templates/${x.id}` : '/templates', { ...f, service_id: Number(f.service_id) }); toast('Gespeichert.'); },
  });
}

export async function templates(page) {
  const [list, texts] = await Promise.all([api('GET', '/templates'), api('GET', '/snippets')]);
  const act = (name, id, label, symbol, red) => html`<button type="button" class="pk-iconbtn ${red ? 'pk-iconbtn--red' : ''}" data-act="${name}" data-id="${id}" aria-label="${label}" data-pk-tip="${label}">${icon(symbol)}</button>`;
  page.innerHTML = html`<div class="pk-pagehead"><div><h1>Vorlagen</h1><p>Für alles, was immer wieder vorkommt</p></div></div>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Ticketvorlagen</h2><button type="button" class="pk-btn pk-btn--small" data-act="ticket">${icon('plus')} Neue Vorlage</button></div>${list.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Vorlage</th><th>Leistung</th><th>Checkliste</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${list.map((x) => html`<tr><td><b>${x.name}</b><small>${x.title}</small></td><td data-label="Leistung">${x.service || html`<span class="pk-muted">–</span>`}</td><td data-label="Checkliste">${x.checklist ? `${x.checklist.split('\n').length} Punkte` : html`<span class="pk-muted">–</span>`}</td><td class="pk-table__act">${act('ticket', x.id, `${x.name} bearbeiten`, 'pencil')}${act('drop-ticket', x.id, `${x.name} löschen`, 'trash', true)}</td></tr>`)}</tbody></table></div>` : c.empty('list', 'Noch keine Ticketvorlagen', 'Beim Anlegen eines Tickets wählst du sie aus: Titel, Beschreibung, Leistung und Checkliste stehen dann schon da.')}</section>
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Textbausteine</h2><button type="button" class="pk-btn pk-btn--small" data-act="text">${icon('plus')} Neuer Textbaustein</button></div>${texts.length ? html`<div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Name</th><th>Text</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
      ${texts.map((x) => html`<tr><td><b>${x.name}</b></td><td data-label="Text">${x.text.length > 120 ? x.text.slice(0, 120) + '…' : x.text}</td><td class="pk-table__act">${act('text', x.id, `${x.name} bearbeiten`, 'pencil')}${act('drop-text', x.id, `${x.name} löschen`, 'trash', true)}</td></tr>`)}</tbody></table></div>` : c.empty('mail', 'Noch keine Textbausteine', 'Beim Antworten im Ticket fügst du sie mit einem Klick ein.')}</section>`;
  const find = (l, id) => l.find((x) => String(x.id) === id);
  const drop = async (title, path) => { if (await window.pk95ui.confirm({ title, text: 'Das lässt sich nicht rückgängig machen.', button: 'Löschen' })) { await api('DELETE', path); toast('Gelöscht.'); return true; } };
  const actions = { ticket: (id) => editTemplate(find(list, id)), text: (id) => editSnippet(find(texts, id)), 'drop-ticket': (id) => drop('Vorlage löschen?', `/templates/${id}`), 'drop-text': (id) => drop('Textbaustein löschen?', `/snippets/${id}`) };
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-act]');
    if (b) try { if (await actions[b.dataset.act](b.dataset.id)) reload(); } catch (error) { oops(error); }
  });
}
