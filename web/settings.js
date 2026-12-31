// Settings: general, mailbox, AI, users and the own account.
import * as c from './core.js';
import { reload } from './tickets.js';
import { slaFields, slaValues } from './pages.js';
import { editHours } from './week.js';
import { microsoft, bindVia, connection, connected } from './microsoft.js';
import { passkeyProblem, createPasskey, deviceName } from './passkey.js';
const { html, icon, api, state, isAdmin, field, input, area, select, check, dialog, toast, oops } = c;

const areas = [['', 'cog', 'Allgemein', general, true], ['setup', 'check', 'Einrichtung', setup, true], ['response', 'clock', 'Reaktionszeiten', response, true], ['portal', 'globe', 'Kundenportal', portal, true], ['map', 'rocket', 'Fahrweg', roads, true], ['backup', 'archive', 'Sicherung', backup, true], ['notify', 'signal', 'Benachrichtigungen', notifications, true], ['mailbox', 'mail', 'Postfach', mailbox, true], ['microsoft', 'link', 'Microsoft 365', (el) => microsoft(el, { panel, secret, save, tester }), true], ['ai', 'sparkles', 'KI', ai, true], ['roles', 'shield', 'Rollen', roles, true], ['users', 'user', 'Benutzer', users, true], ['account', 'key', 'Mein Konto', account]];

export async function page(el, { params, title }) {
  const name = params[0] || (isAdmin() ? '' : 'account');
  const area = areas.find(([key, , , , admin]) => key === name && (!admin || isAdmin()));
  if (!area) throw new c.Problem('Diese Seite gibt es nicht.', {}, 404);
  title(`Einstellungen: ${area[2]}`);
  el.innerHTML = html`<div class="pk-pagehead"><div><h1>Einstellungen</h1><p>${name === 'account' ? 'Gelten nur für dich' : 'Gelten für alle Benutzer'}</p></div></div>
    <nav class="pk-tabbar" aria-label="Bereiche der Einstellungen">${areas.filter((a) => !a[4] || isAdmin()).map(([key, symbol, label]) => html`<a href="/settings${key ? '/' + key : ''}"${key === name ? html` aria-current="page"` : ''}>${icon(symbol)}<span>${label}</span></a>`)}</nav><div class="pk-stack" data-area></div>`;
  await area[3](el.querySelector('[data-area]'));
}

const panel = (title, body, foot) => html`<section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">${title}</h2></div><form class="pk-form">${body}<div class="pk-actions pk-actions--end pk-form__wide">${foot || ''}<button type="submit" class="pk-btn">Speichern</button></div></form></section>`;
const secret = (name, label, isSet, help) => field(label, (id) => html`<div class="pk-inputwrap"><input class="pk-input" id="${id}" name="${name}" type="password" autocomplete="new-password" placeholder="${isSet ? 'gesetzt, leer lassen zum Behalten' : ''}"><button type="button" class="pk-iconbtn" data-pk-password aria-pressed="false" aria-label="Anzeigen">${icon('eye')}</button></div>`, { help });
/** Sends the whole form of an area; the rest of the settings stays. */
async function save(body) {
  await api('PUT', '/settings', body);
  Object.assign(state, await api('GET', '/session'));
  toast('Gespeichert.');
}
/** A button that tests the values of the form without saving them. */
function tester(form, path, read, answer) {
  form.querySelector('[data-test]').addEventListener('click', async (e) => {
    const b = e.currentTarget;
    b.disabled = true;
    form.querySelector('[data-result]')?.remove();
    form.querySelector('[data-note]')?.remove();
    try {
      const note = answer(await api('POST', path, read()));
      form.insertAdjacentHTML('beforeend', html`<div class="pk-note pk-note--${note.bad ? 'yellow' : 'green'} pk-form__wide" role="status" data-result><div>${note.text}</div></div>`);
    } catch (error) { c.showProblem(form, error); } finally { b.disabled = false; }
  });
}

// what the number of a ticket may look like: format, when the count begins anew, digits
const numberForms = [
  ['plain', 'Nur fortlaufend', 'T-{NR}', '', 0], ['year', 'Mit Jahr', 'T-{JAHR}-{NR}', '', 0], ['date', 'Mit Datum', 'T-{JAHR}{MONAT}{TAG}-{NR}', '', 0],
  ['daily', 'Mit Datum, jeden Tag ab 1', 'T-{JAHR}{MONAT}{TAG}-{NR}', 'day', 2], ['yearly', 'Mit Jahr, jedes Jahr ab 1', 'T-{JAHR}-{NR}', 'year', 4],
];
/** The number a ticket would get now. */
function sampleNumber(format, restart, digits, next) {
  const [y, m, d] = c.isoDay(new Date()).split('-');
  return format.replaceAll('{JAHR}', y).replaceAll('{JJ}', y.slice(2)).replaceAll('{MONAT}', m).replaceAll('{TAG}', d).replaceAll('{NR}', String(next[restart]).padStart(digits, '0'));
}

async function general(el) {
  const { settings: s, number_next: next } = await api('GET', '/settings');
  const form = numberForms.find(([, , f, r, n]) => f === s.number_format && r === s.number_restart && n === s.number_digits)?.[0] || 'own';
  el.innerHTML = html`${panel('Ablauf', html`${check('review_new', 'Neue Tickets prüft zuerst die Disposition', s.review_new, 'Tickets aus E-Mail, Monitoring und von Technikern stehen dann im Eingang, bis sie jemand annimmt. Bearbeiten kann man sie trotzdem schon.')}${check('watch_many', 'Mehrere Stoppuhren gleichzeitig', s.watch_many, 'Ohne Häkchen läuft bei jedem nur eine: Startest du die nächste, pausiert die andere von selbst.')}`)}
    ${panel('Ticketnummer', html`${field('Aussehen', select('form', [...numberForms.map(([id, label, f, r, n]) => [id, label, sampleNumber(f, r, n, next)]), ['own', 'Eigenes Format', '']], form), { wide: true })}
      <div class="pk-form__wide pk-form" data-own hidden>${field('Format', input('number_format', s.number_format, { maxlength: 60 }), { wide: true, help: 'Platzhalter: {NR} laufende Nummer, {JAHR}, {JJ} Jahr mit zwei Stellen, {MONAT}, {TAG}. Dazu Buchstaben, Ziffern, Punkt und Bindestrich.' })}
        ${field('Zählung beginnt neu', select('number_restart', [['', 'Nie'], ['year', 'Jedes Jahr'], ['month', 'Jeden Monat'], ['day', 'Jeden Tag']], s.number_restart))}${field('Mindestens so viele Stellen', input('number_digits', s.number_digits, { type: 'number', min: 0, max: 8 }), { help: '4 macht aus 7 eine 0007.' })}</div>
      <div class="pk-note pk-form__wide" data-number></div>`)}
    ${panel('Berechnete Zeit', html`${field('Abrechnungstakt', select('interval', c.intervals, s.interval), { help: 'Auf diesen Takt wird aufgerundet, bevor die Zeiten ans Abrechnungssystem gehen. Leistung und Kunde können einen eigenen haben, der des Kunden geht vor.' })}
      ${field('Zusammenfassen', select('grouping', c.groupings, s.grouping), { help: 'Was zusammengezählt wird, bevor aufgerundet wird.' })}
      <div class="pk-note pk-form__wide" data-example></div>`)}
    ${panel('Deine Firma', html`${field('Name', input('company', s.company), { wide: true })}${field('Anschrift', area('company_address', s.company_address, { rows: 3 }))}${field('Kontakt', area('company_contact', s.company_contact, { rows: 3 }), { help: 'Steht mit Name und Anschrift auf dem Arbeitsbericht.' })}`)}`;
  const [flow, numbers, bill, company] = el.querySelectorAll('form'), box = el.querySelector('[data-example]');
  // the same four times under every rule, so the choice explains itself
  const example = () => {
    const step = Number(bill.elements.interval.value), up = (m) => Math.ceil(m / step) * step;
    const total = { entry: up(7) * 3 + up(12), day: up(14) + up(7) + up(12), service: up(21) + up(12), ticket: up(33) }[bill.elements.grouping.value];
    box.innerHTML = html`<div><b>Beispiel: ${c.hours(33)} gearbeitet, ${c.hours(total)} berechnet</b>Fernwartung am Montag 7 und 7 Minuten, am Dienstag 7 Minuten. Dazu eine zweite Fernwartung im selben Ticket mit 12 Minuten.</div>`;
  };
  example();
  bill.addEventListener('change', example);
  const chosen = () => { // of the form chosen, or what was typed
    const x = numbers.elements, known = numberForms.find(([id]) => id === x.form.value);
    return known ? { number_format: known[2], number_restart: known[3], number_digits: known[4] } : { number_format: x.number_format.value.trim(), number_restart: x.number_restart.value, number_digits: Number(x.number_digits.value || 0) };
  };
  const showNumber = () => {
    const f = chosen();
    const own = numbers.elements.form.value === 'own';
    numbers.querySelector('[data-own]').hidden = !own;
    for (const k of ['number_format', 'number_restart', 'number_digits']) {
      const x = numbers.elements[k];
      if (!own && x.value !== String(f[k])) { x.value = f[k]; x.setCustomValidity(''); x.dispatchEvent(new Event('change')); } // where an own format begins
      x.disabled = !own; // what is not shown must not keep the form from being saved
    }
    numbers.querySelector('[data-number]').innerHTML = html`<div><b>So heißt ein neues Ticket: ${sampleNumber(f.number_format, f.number_restart, f.number_digits, next)}</b>Vorhandene Tickets behalten ihre Nummer. So kommen Antworten von Kunden weiter im richtigen Ticket an.</div>`;
  };
  showNumber();
  numbers.addEventListener('input', showNumber);
  numbers.addEventListener('change', showNumber);
  c.onSubmit(numbers, () => save(chosen()));
  c.onSubmit(flow, (f) => save(f));
  c.onSubmit(bill, (f) => save({ ...f, interval: Number(f.interval) }));
  c.onSubmit(company, (f) => save(f));
}

/** The encrypted copy on another machine. */
function outside({ settings: s, outside_password_set: passwordSet, outside_cipher_set: cipherSet }, b) {
  const o = b.outside, note = !s.outside_on ? '' : o.error ? html`<div class="pk-note pk-note--red pk-form__wide" role="alert"><div><b>Die letzte Kopie hat nicht geklappt</b>${o.error} Der nächste Versuch läuft zur vollen Stunde.${o.at ? ` Draußen liegt noch die Sicherung vom ${c.when(o.at)}.` : ''}</div></div>` : o.at ? html`<div class="pk-note pk-note--green pk-form__wide"><div><b>Zuletzt kopiert: ${c.when(o.at)}</b><span class="pk-break--any">${o.name}.age</span>, ${c.fileSize(o.size)}</div></div>` : html`<div class="pk-note pk-form__wide"><div><b>Noch nichts kopiert</b>Die nächste Sicherung geht von selbst hinaus.</div></div>`;
  return panel('Kopie nach draußen', html`<p class="pk-muted pk-form__wide" data-outside>Nach jeder Sicherung geht eine verschlüsselte Kopie per SFTP auf ein anderes Gerät, zum Beispiel ein NAS oder eine Hetzner Storage Box. Klappt es nicht, kommt eine Benachrichtigung.</p>${note}
    ${check('outside_on', 'Sicherungen nach draußen kopieren', s.outside_on)}
    ${field('Server', input('outside_host', s.outside_host, { placeholder: 'u12345.your-storagebox.de' }))}${field('Port', input('outside_port', s.outside_port, { type: 'number', min: 1, max: 65535 }), { help: 'Storage Box: 23. Die meisten NAS: 22.' })}
    ${field('Benutzername', input('outside_user', s.outside_user, { autocomplete: 'off' }))}${secret('outside_password', 'Passwort des Servers', passwordSet)}
    ${field('Ordner', input('outside_dir', s.outside_dir), { help: 'Wird angelegt. Jede Installation braucht einen eigenen.' })}${field('Behalten (Anzahl)', input('outside_keep', s.outside_keep, { type: 'number', min: 1, max: 1000 }), { help: 'Ältere Kopien werden dort gelöscht.' })}
    <input type="hidden" name="outside_key" value="${s.outside_key}"><p class="pk-help pk-form__wide" data-known hidden>Bestätigter Server: <span class="pk-mono pk-break--any">${b.fingerprint}</span> <button type="button" class="pk-link" data-forget>Neu bestätigen</button></p>
    <fieldset class="pk-group pk-form__wide"><legend>Verschlüsselung</legend><div class="pk-form">${secret('outside_cipher', 'Passwort der Sicherung', cipherSet, 'Mindestens 12 Zeichen. Ein neues gilt ab der nächsten Kopie, ältere behalten ihres.')}<div class="pk-actions tk-suggest"><button type="button" class="pk-btn pk-btn--plain" data-suggest>${icon('refresh')} Vorschlagen</button></div>
      <div class="pk-form__wide" data-noted hidden>${check('outside_noted', 'Ich habe das Passwort woanders aufgeschrieben', false, 'Zum Beispiel in deinem Passwort-Tresor. Ohne dieses Passwort lässt sich keine Kopie öffnen, auch nicht von uns. PK95 Ticket zeigt es nicht noch einmal an.')}</div></div></fieldset>`,
  html`${s.outside_on ? html`<button type="button" class="pk-btn pk-btn--plain" data-copy-now>Jetzt kopieren</button>` : ''}<button type="button" class="pk-btn pk-btn--plain" data-try>Verbindung prüfen</button>`);
}

function outsideForm(form) {
  const f = form.elements, known = form.querySelector('[data-known]'), noted = form.querySelector('[data-noted]');
  const read = () => { const v = c.values(form); delete v.outside_noted; return { ...v, outside_port: Number(v.outside_port), outside_keep: Number(v.outside_keep) }; };
  const say = (tone, text) => { form.querySelector('[data-result]')?.remove(); if (text) form.insertAdjacentHTML('beforeend', html`<div class="pk-note pk-note--${tone} pk-form__wide" role="status" data-result><div>${text}</div></div>`); };
  const forget = () => { f.outside_key.value = ''; known.hidden = true; };
  known.hidden = !f.outside_key.value;
  for (const k of ['outside_host', 'outside_port']) f[k].addEventListener('input', forget); // another server has to say who it is
  form.querySelector('[data-forget]').addEventListener('click', () => { forget(); say('yellow', 'Gib das Passwort des Servers noch einmal ein und prüfe dann die Verbindung.'); f.outside_password.focus(); });
  f.outside_cipher.addEventListener('input', () => { noted.hidden = !f.outside_cipher.value; });
  form.querySelector('[data-suggest]').addEventListener('click', () => {
    const letters = 'abcdefghjkmnpqrstuvwxyz23456789', pick = () => { const n = new Uint8Array(1); do crypto.getRandomValues(n); while (n[0] >= 256 - 256 % letters.length); return letters[n[0] % letters.length]; };
    f.outside_cipher.value = [...Array(5)].map(() => [...Array(5)].map(pick).join('')).join('-');
    f.outside_cipher.type = 'text';
    f.outside_cipher.dispatchEvent(new Event('input', { bubbles: true }));
    f.outside_cipher.select();
  });
  form.querySelector('[data-try]').addEventListener('click', async (e) => {
    const b = e.currentTarget;
    b.disabled = true;
    form.querySelector('[data-note]')?.remove();
    say();
    try {
      let r = await api('POST', '/settings/check-outside', read());
      if (!r.ok) {
        if (!await window.pk95ui.confirm({ title: 'Ist das dein Server?', text: `${f.outside_host.value} weist sich so aus: ${r.fingerprint}. Vergleiche das mit der Angabe deines NAS oder von Hetzner. Dein Passwort hat der Server noch nicht bekommen. PK95 Ticket merkt ihn sich und verbindet sich künftig nur mit ihm.`, button: 'Ja, das ist er', tone: 'blue' })) return;
        f.outside_key.value = r.key;
        r = await api('POST', '/settings/check-outside', read());
      }
      say('green', 'Die Verbindung klappt, eine Probedatei ließ sich schreiben, lesen und löschen. Jetzt noch speichern.');
    } catch (error) { c.showProblem(form, error); } finally { b.disabled = false; }
  });
  form.querySelector('[data-copy-now]')?.addEventListener('click', async (e) => { const b = e.currentTarget; b.disabled = true; try { await api('POST', '/backups/outside'); toast('Kopiert.'); reload(); } catch (error) { oops(error); b.disabled = false; } });
  c.onSubmit(form, async () => {
    if (f.outside_cipher.value && !f.outside_noted.checked) throw new c.Problem('Schreib das Passwort der Sicherung zuerst woanders auf und setz dann das Häkchen.', { outside_noted: 'Schreib das Passwort zuerst woanders auf und setz dann das Häkchen.' });
    await save(read());
    reload();
  });
}

/** What is still to set up, with the way there. */
async function setup(el) {
  const steps = await api('GET', '/setup-steps'), open = (x) => !x.done && !x.skipped;
  const row = (x) => html`<li class="${x.done ? 'tk-stepdone' : ''}"><span class="tk-stepmark" aria-hidden="true">${icon(x.done ? 'check' : x.skipped ? 'x' : 'arrow-right')}</span><div><b>${x.title}</b><small>${x.done ? 'Eingerichtet' : x.skipped ? 'Brauchst du nicht' : x.text}</small></div>
    <span class="pk-actions">${open(x) ? html`<a class="pk-btn pk-btn--plain pk-btn--small" href="${x.link}">Einrichten</a><button type="button" class="pk-link" data-skip="${x.key}">Brauche ich nicht</button>` : x.skipped ? html`<button type="button" class="pk-link" data-skip="${x.key}" data-again>Doch zeigen</button>` : html`<a class="pk-link" href="${x.link}">Öffnen</a>`}</span></li>`;
  const part = (title, list, text) => { const left = list.filter(open).length; return html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">${title}</h2><span class="pk-muted">${left ? text(left) : 'Alles erledigt'}</span></div><ul class="tk-steps">${[...list.filter(open), ...list.filter((x) => !open(x))].map(row)}</ul></section>`; };
  el.innerHTML = html`${part('Das gehört dazu', steps.filter((x) => !x.extra), (n) => n === 1 ? 'Ein Schritt fehlt noch' : `${n} Schritte fehlen noch`)}${part('Wenn du magst', steps.filter((x) => x.extra), (n) => n === 1 ? 'Noch eine Möglichkeit' : `Noch ${n} Möglichkeiten`)}`;
  el.addEventListener('click', async (e) => { const b = e.target.closest('[data-skip]'); if (!b) return; try { await api('PUT', '/setup-steps', { key: b.dataset.skip, skip: !('again' in b.dataset) }); reload(); } catch (error) { oops(error); } });
}

async function backup(el) {
  const [d, b] = await Promise.all([api('GET', '/settings'), api('GET', '/backups')]), s = d.settings;
  el.innerHTML = html`${b.error ? html`<div class="pk-note pk-note--red" role="alert"><div><b>Die letzte Sicherung ist fehlgeschlagen</b>${b.error}</div></div>` : ''}
    ${panel('Nächtliche Sicherung', html`<p class="pk-muted pk-form__wide">Jede Nacht kommt alles in eine Datei: Datenbank, Dateien, E-Mails und der Schlüssel für die Passwörter. Der Ordner auf dem Server ist <span class="pk-mono pk-break--any">${b.dir}</span>. Damit auch etwas übrig bleibt, wenn dieser Server ausfällt, richte darunter die Kopie nach draußen ein.</p>
      ${check('backup_on', 'Jede Nacht sichern', s.backup_on)}${field('Ab (Uhr)', input('backup_hour', s.backup_hour, { type: 'number', min: 0, max: 23 }))}${field('Behalten (Anzahl)', input('backup_keep', s.backup_keep, { type: 'number', min: 1, max: 365 }), { help: 'Ältere werden gelöscht.' })}`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-now>Jetzt sichern</button>`)}
    ${outside(d, b)}
    <section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Vorhandene Sicherungen</h2></div>${b.items.length ? html`<ul class="pk-list">${b.items.map((f) => html`<li><time>${c.when(f.created)}</time><div class="pk-mono">${f.name}</div><span>${c.fileSize(f.size)}</span></li>`)}</ul>` : c.empty('archive', 'Noch keine Sicherung', 'Die erste entsteht heute Nacht, oder jetzt mit dem Knopf darüber.')}</section>`;
  const form = el.querySelector('form');
  c.onSubmit(form, async (f) => { await save({ backup_on: f.backup_on, backup_hour: Number(f.backup_hour), backup_keep: Number(f.backup_keep) }); reload(); });
  form.querySelector('[data-now]').addEventListener('click', async (e) => { e.target.disabled = true; try { await api('POST', '/backups'); toast('Gesichert.'); reload(); } catch (error) { oops(error); e.target.disabled = false; } });
  outsideForm(el.querySelector('[data-outside]').closest('form'), b);
}

async function notifications(el) {
  const { settings: s, ntfy_token_set: ntfySet, telegram_token_set: telegramSet } = await api('GET', '/settings');
  el.innerHTML = panel('Benachrichtigungen aufs Handy', html`<fieldset class="pk-group pk-form__wide"><legend>Benachrichtigen bei</legend><div class="pk-stack">${check('notify_new', 'Neuem Ticket aus E-Mail oder Monitoring', s.notify_new)}${check('notify_answer', 'Antwort eines Kunden', s.notify_answer)}${check('notify_wake', 'Wiedervorlage eines Tickets', s.notify_wake)}${check('notify_mention', 'Erwähnung in einer Notiz', s.notify_mention)}${check('notify_trouble', 'Problemen mit Postfach oder Sicherung', s.notify_trouble)}</div></fieldset>
      ${check('notify_details', 'Kunde und Titel mitschicken', s.notify_details, 'Ohne Häkchen stehen nur Ticketnummer und Dringlichkeit in der Nachricht. Telegram und ntfy.sh laufen auf fremden Servern.')}
      ${field('Adresse von PK95 Ticket', input('public_url', s.public_url || location.origin, { type: 'url' }), { wide: true, help: 'Für den Link in der Nachricht.' })}
      <fieldset class="pk-group pk-form__wide"><legend>Telegram</legend><div class="pk-form">${check('telegram_on', 'Über Telegram schicken', s.telegram_on)}${secret('telegram_token', 'Token des Bots', telegramSet, 'Schreib in Telegram an @BotFather und lege mit /newbot einen Bot an.')}${field('Chat-ID', input('telegram_chat', s.telegram_chat), { help: 'Schreib deinem Bot zuerst selbst etwas. Deine ID nennt dir zum Beispiel @userinfobot.' })}</div></fieldset>
      <fieldset class="pk-group pk-form__wide"><legend>ntfy</legend><div class="pk-form">${check('ntfy_on', 'Über ntfy schicken', s.ntfy_on)}${field('Adresse mit Thema', input('ntfy_url', s.ntfy_url, { type: 'url', placeholder: 'https://ntfy.example.com/tickets' }))}${secret('ntfy_token', 'Token', ntfySet, 'Nur nötig, wenn das Thema geschützt ist.')}</div></fieldset>`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-test>Testnachricht senden</button>`);
  const form = el.querySelector('form'), read = () => c.values(form);
  tester(form, '/settings/check-notify', read, () => ({ text: 'Verschickt. Schau auf dein Handy.' }));
  c.onSubmit(form, async () => { await save(read()); reload(); });
}

async function mailbox(el) {
  const all = await api('GET', '/settings'), { settings: s, mail_password_set: isSet, smtp_password_set: outSet } = all, person = s.graph_sign_in === 'person', there = connected(all);
  const fetched = s.mail_via === 'graph' ? (person ? s.graph_account : s.mail_box) : s.mail_user; // whose mailbox comes in
  // most mailboxes send through the server they are read from
  if (!s.smtp_host && s.mail_host) Object.assign(s, { smtp_host: s.mail_host, smtp_user: s.mail_user, smtp_from: s.mail_user.includes('@') ? s.mail_user : '' });
  el.innerHTML = html`${panel('Support-Postfach', html`<p class="pk-muted pk-form__wide">Neue E-Mails werden abgerufen und werden von selbst zu Tickets. Beim ersten Abruf bleibt alles liegen, was schon im Postfach ist. Gelöscht wird dort nie etwas.</p>
      ${check('mail_on', 'Postfach abrufen', s.mail_on)}${field('Wo liegt das Postfach?', select('mail_via', [['imap', 'Mailserver (IMAP)'], ['graph', 'Microsoft 365']], s.mail_via), { wide: true })}
      <div class="pk-form pk-form__wide" data-via="imap">${field('Mailserver (IMAP)', input('mail_host', s.mail_host, { placeholder: 'mail.example.com', autocapitalize: 'none' }))}${field('Port', input('mail_port', s.mail_port, { type: 'number', min: 1, max: 65535 }))}
      ${field('Benutzername', input('mail_user', s.mail_user, { placeholder: 'support@example.com', autocomplete: 'off', autocapitalize: 'none' }))}${secret('mail_password', 'Passwort', isSet)}
      ${field('Verschlüsselung', select('mail_security', [['tls', 'SSL/TLS (Port 993)'], ['starttls', 'STARTTLS (Port 143)'], ...(s.mail_security === 'none' ? [['none', 'Keine']] : [])], s.mail_security))}</div>
      <div class="pk-form pk-form__wide" data-via="graph">${connection(s, there, 'Abgerufen')}${person ? '' : field('Adresse des Postfachs', input('mail_box', s.mail_box, { type: 'email', placeholder: 'support@example.com' }), { wide: true, help: 'Es darf auch ein gemeinsames Postfach sein.' })}</div>
      ${field('Ordner', input('mail_folder', s.mail_folder), { help: html`<span data-via="graph">Posteingang, oder ein eigener wie „Posteingang/Support“. Was du dorthin verschiebst, wird auch zum Ticket.</span>` })}
      ${field('Abrufen alle (Minuten)', input('mail_minutes', s.mail_minutes, { type: 'number', min: 1, max: 1440 }))}<div class="pk-form__wide" data-via="imap">${check('mail_mark_seen', 'Abgerufene E-Mails als gelesen markieren', s.mail_mark_seen, 'Sonst bleibt das Postfach ganz unverändert.')}</div>`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-test>Verbindung prüfen</button>`)}
  ${panel('Antworten verschicken', html`<p class="pk-muted pk-form__wide">Damit antwortest du dem Kunden direkt aus dem Ticket. Seine Antwort darauf landet wieder im Ticket. Von selbst verschickt PK95 Ticket nie etwas.</p>
      ${check('smtp_on', 'Antworten aus dem Ticket erlauben', s.smtp_on)}${field('Versand über', select('smtp_via', [['smtp', 'Mailserver (SMTP)'], ['graph', 'Microsoft 365']], s.smtp_via), { wide: true })}
      <div class="pk-form pk-form__wide" data-via="smtp">${field('Mailserver (SMTP)', input('smtp_host', s.smtp_host, { placeholder: 'mail.example.com', autocapitalize: 'none' }))}${field('Port', input('smtp_port', s.smtp_port, { type: 'number', min: 1, max: 65535 }))}
      ${field('Benutzername', input('smtp_user', s.smtp_user, { placeholder: 'support@example.com', autocomplete: 'off', autocapitalize: 'none' }))}${secret('smtp_password', 'Passwort', outSet, 'Leer lassen, wenn Server und Benutzername dieselben sind wie beim Postfach oben.')}
      ${field('Verschlüsselung', select('smtp_security', [['tls', 'SSL/TLS (Port 465)'], ['starttls', 'STARTTLS (Port 587)'], ...(s.smtp_security === 'none' ? [['none', 'Keine']] : [])], s.smtp_security))}</div>
      <div class="pk-form pk-form__wide" data-via="graph">${connection(s, there, 'Verschickt')}</div>
      <div class="pk-form__wide" data-via="${person ? 'smtp' : 'smtp graph'}">${field('Absenderadresse', input('smtp_from', s.smtp_from, { type: 'email', placeholder: 'support@example.com' }), { help: html`<span data-via="smtp">Am besten die des Support-Postfachs, sonst kommen Antworten dort nicht an.</span><span data-via="graph">Dieses Postfach muss es bei Microsoft 365 geben. Es darf auch ein gemeinsames sein.</span>` })}</div>
      <div class="pk-form pk-form__wide" data-via="graph">${field('Antworten gehen an', input('smtp_reply', s.smtp_reply || (s.smtp_via !== 'graph' && s.mail_on && fetched.includes('@') ? fetched : ''), { type: 'email', placeholder: 'support@example.com' }), { help: 'Nur nötig, wenn PK95 Ticket ein anderes Postfach abruft als das des Absenders. Leer: an den Absender.' })}
        ${field('Testmail an', input('test_to', '', { type: 'email', placeholder: 'du@example.com' }), { help: 'Nur für „Testmail verschicken“. Gespeichert wird das nicht.' })}
        <p class="pk-help pk-form__wide">Anhänge gehen über Microsoft 365 nur bis zusammen etwa 2 MB. Eine Kopie jeder Antwort liegt dort unter „Gesendet“.</p></div>
      ${field('Signatur', area('signature', s.signature, { rows: 4 }), { wide: true, help: 'Steht unter jeder Antwort, mit Grußformel.' })}`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-test>Verbindung prüfen</button>`)}`;
  const [form, out] = el.querySelectorAll('form'), readOut = () => ({ ...c.values(out), smtp_port: Number(out.elements.smtp_port.value), smtp_password: out.elements.smtp_password.value });
  out.elements.smtp_security.addEventListener('change', (e) => { out.elements.smtp_port.value = e.target.value === 'tls' ? 465 : 587; });
  bindVia(out, 'smtp_via');
  bindVia(form, 'mail_via');
  const label = () => { out.querySelector('[data-test]').textContent = out.elements.smtp_via.value === 'graph' ? 'Testmail verschicken' : 'Verbindung prüfen'; };
  out.elements.smtp_via.addEventListener('change', label);
  label();
  tester(out, '/settings/check-smtp', readOut, (r) => ({ text: r.sent ? html`Microsoft hat die Testmail an <b>${r.sent}</b> angenommen. Schau nach, ob sie ankommt.` : 'Die Anmeldung klappt. Verschickt wurde nichts.' }));
  c.onSubmit(out, async () => { await save(readOut()); reload(); });
  const read = () => { const f = c.values(form); return { ...f, mail_port: Number(f.mail_port), mail_minutes: Number(f.mail_minutes), mail_password: form.elements.mail_password.value }; };
  form.elements.mail_security.addEventListener('change', (e) => { form.elements.mail_port.value = e.target.value === 'tls' ? 993 : 143; });
  tester(form, '/settings/check-mail', read, (r) => ({ text: `Die Anmeldung klappt. Im Ordner ${r.messages === 1 ? 'liegt eine E-Mail' : `liegen ${r.messages} E-Mails`}.` }));
  c.onSubmit(form, async () => { await save(read()); reload(); });
}

const perMillion = (v) => (v / 1e6).toLocaleString('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 6, useGrouping: false });

/** The built-in rules of a use, to be written anew, and what stays as it is. */
const rulesOf = (t, v) => html`<details class="pk-more pk-form__wide"><summary>${icon('chevron-down')}<span>Eingebaute Regeln <span class="pk-badge pk-badge--blue" data-changed="${t.id}"${v.base ? '' : html` hidden`}>Geändert</span></span></summary><div class="pk-stack">
    ${v.base && v.base_of !== t.version ? html`<div class="pk-note pk-note--yellow"><div><b>Die eingebauten Regeln sind inzwischen neuer als deine</b>Vergleiche sie hier. Willst du etwas übernehmen, trag es unten ein.<div class="tk-said tk-text">${t.rules}</div></div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-keep="${t.id}">Meine behalten</button></div>` : ''}
    ${field('Regeln', area(`base:${t.id}`, v.base || t.rules, { rows: 14, maxlength: 8000 }), { help: 'Ändere hier, wie die KI arbeitet. Für kleine Ergänzungen reichen meist deine Anweisungen oben, sie gehen diesen Regeln vor.' })}
    <div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-reset="${t.id}">${icon('refresh')} Auf eingebaute Regeln zurücksetzen</button></div>
    <div><span class="pk-label">Kommt immer dazu und bleibt fest</span><div class="tk-said tk-text">${t.fixed}</div></div></div></details>`;

async function ai(el) {
  const { settings: s, tasks, ai_token_set: isSet } = await api('GET', '/settings');
  const known = Object.keys(s.ai_prices).sort(), models = (value) => [...new Set([...known, ...(value ? [value] : [])])].map((m) => [m, m]);
  const row = (name = '', p) => html`<tr><td><input class="pk-input" name="model" value="${name}" aria-label="Modell" autocapitalize="none"></td>${['input', 'cached', 'output'].map((k, i) => html`<td data-label="${['Eingabe', 'Aus dem Cache', 'Ausgabe'][i]}"><input class="pk-input" name="${k}" value="${p ? perMillion(p[k]) : ''}" inputmode="decimal" aria-label="${['Eingabe', 'Aus dem Cache', 'Ausgabe'][i]}"></td>`)}<td class="pk-table__act"><button type="button" class="pk-iconbtn pk-iconbtn--red" data-remove aria-label="Modell entfernen">${icon('trash')}</button></td></tr>`;
  el.innerHTML = html`${panel('Zugang', html`${check('ai_on', 'KI verwenden', s.ai_on, 'Der Hauptschalter für alle Funktionen darunter.')}${secret('ai_token', 'Inference-Token', isSet, 'Hetzner Console, dein Projekt, Inference, Create Inference Token')}
      ${field('Modell', select('ai_model', models(s.ai_model), s.ai_model), { help: 'Gilt für alle Funktionen, die kein eigenes haben. Weitere Modelle trägst du unten bei den Preisen ein.' })}${check('ai_images', 'Bilder aus E-Mails mitlesen', s.ai_images, 'Screenshots und Fotos des Kunden gehen dann mit an die KI. Bei Hetzner können das GLM 5.3 Flash und Qwen4 35B, andere Modelle bekommen nur den Text.')}${field('Frage und Antwort aufbewahren (Tage)', input('ai_keep', s.ai_keep, { type: 'number', min: 0, max: 365 }), { help: 'So lange kannst du im KI-Protokoll nachlesen, was an die KI ging und was sie geantwortet hat. 0 heißt: nichts speichern.' })}${field('Adresse', input('ai_url', s.ai_url, { type: 'url' }), { wide: true, help: 'Hetzner: https://inference.hetzner.com/v1. Andere Dienste mit OpenAI-Schnittstelle gehen auch.' })}`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-test>KI testen</button>`)}
    ${panel('Infos für die KI', html`${field('Was die KI über euch wissen soll', area('ai_info', s.ai_info, { rows: 5, maxlength: 4000, placeholder: 'Zum Beispiel:\nWir sind ein IT-Dienstleister für Arztpraxen.\nErreichbar Mo bis Fr 8 bis 17 Uhr, Notfälle unter 030 5550100.\nKunden siezen wir immer.' }), { wide: true, help: 'Gilt für alle Funktionen und geht bei jedem Aufruf mit an die KI. Schreib hier keine Passwörter hinein.' })}`)}
    ${panel('Funktionen', html`${tasks.map((t) => { const v = s.ai_tasks[t.id] || {}; return html`<fieldset class="pk-group pk-form__wide"><legend>${t.name}</legend><div class="pk-form">${check(`on:${t.id}`, 'Eingeschaltet', v.on, t.text)}${field('Modell', select(`model:${t.id}`, [['', `Wie oben (${s.ai_model})`], ...models(v.model)], v.model))}
      ${field('Deine Anweisungen', area(`rules:${t.id}`, v.rules, { rows: 3, maxlength: 4000, placeholder: `Zum Beispiel:\n${t.hint}` }), { wide: true, help: t.id === 'mail_ticket' ? '' : 'Grußformel und Signatur kommen vom System, wenn unter Postfach eine Signatur steht. Dazu brauchst du hier nichts zu schreiben.' })}
      ${t.id === 'remind' ? field('Erinnern nach (Tagen)', input('remind_days', s.remind_days, { type: 'number', min: 1, max: 90, required: true }), { help: 'Gerechnet ab deiner letzten E-Mail. Das Ticket muss auf „Wartet“ stehen.' }) : ''}${rulesOf(t, v)}
      ${t.id === 'mail_ticket' ? check('ai_filter', 'Werbung aussortieren', s.ai_filter, 'Aussortiertes bleibt im Postfach sichtbar und lässt sich dort doch noch zum Ticket machen.') : ''}${t.id === 'mail_ticket' ? check('ai_services', 'Passende Leistungen gleich anlegen', s.ai_services, 'Aus deinem Katalog, nur solche nach Zeit. Du trägst dann nur noch die Zeit ein.') : ''}</div></fieldset>`; })}`)}
    <section class="pk-panel"><div class="pk-panel__head"><h2 class="pk-panel__title">Modelle und Preise</h2><a class="pk-link" href="/ai">Zum KI-Protokoll</a></div><form class="pk-stack"><p class="pk-muted">Euro netto je 1 Million Tokens, daraus rechnet das Protokoll die Kosten. Eingetragen sind die Preise von Hetzner, Stand Dezember 2026. Ändert Hetzner sie, trag sie hier nach. Schon Protokolliertes behält seine Kosten.</p>
      <div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Modell</th><th>Eingabe</th><th>Aus dem Cache</th><th>Ausgabe</th><th><span class="pk-sr">Entfernen</span></th></tr></thead><tbody>${known.map((m) => row(m, s.ai_prices[m]))}</tbody></table></div>
      <div class="pk-actions pk-actions--end"><button type="button" class="pk-btn pk-btn--plain" data-add>${icon('plus')} Modell hinzufügen</button><button type="submit" class="pk-btn">Speichern</button></div></form></section>`;
  const [access, info, uses, prices] = el.querySelectorAll('form'), read = () => ({ ...c.values(access), ai_keep: Number(access.elements.ai_keep.value || 0) }), body = prices.querySelector('tbody');
  tester(access, '/settings/check-ai', read, (r) => r.error ? { bad: true, text: html`<b>Das Token gilt, aber das Modell antwortet nicht wie erwartet</b>${r.error} Verfügbar sind: ${r.models.join(', ')}` } : { text: html`<b>Die KI antwortet</b>Aus der Testmail wurde: „${r.sample}“. Verfügbar sind: ${r.models.join(', ')}` });
  c.onSubmit(access, async () => { await save(read()); reload(); });
  c.onSubmit(info, (f) => save(f));
  c.onSubmit(uses, async (f) => { await save({ ai_filter: f.ai_filter, ai_services: f.ai_services, remind_days: Number(f.remind_days), ai_tasks: Object.fromEntries(tasks.map((t) => [t.id, { on: f[`on:${t.id}`], model: f[`model:${t.id}`], rules: f[`rules:${t.id}`], base: f[`base:${t.id}`], base_of: kept.has(t.id) ? t.version : '' }])) }); reload(); });
  const kept = new Set();
  uses.addEventListener('input', (e) => { const id = e.target.name?.startsWith('base:') && e.target.name.slice(5); if (id) mark(id); });
  const mark = (id) => { uses.querySelector(`[data-changed="${id}"]`).hidden = uses.elements[`base:${id}`].value.trim() === tasks.find((t) => t.id === id).rules; };
  uses.addEventListener('click', (e) => {
    const b = e.target.closest('[data-reset], [data-keep]');
    if (!b) return;
    const id = b.dataset.reset || b.dataset.keep;
    if (b.dataset.keep) kept.add(id); else { const el = uses.elements[`base:${id}`]; el.value = tasks.find((t) => t.id === id).rules; el.dispatchEvent(new Event('input', { bubbles: true })); }
    b.closest('.pk-note')?.remove();
    toast(b.dataset.keep ? 'Deine Regeln bleiben. Jetzt noch speichern.' : 'Die eingebauten Regeln stehen wieder da. Jetzt noch speichern.');
  });
  prices.querySelector('[data-add]').addEventListener('click', () => { body.insertAdjacentHTML('beforeend', row()); body.lastElementChild.querySelector('input').focus(); });
  body.addEventListener('click', (e) => e.target.closest('[data-remove]')?.closest('tr').remove());
  c.onSubmit(prices, async () => {
    const list = {};
    for (const tr of body.rows) {
      const v = Object.fromEntries([...tr.querySelectorAll('input')].map((x) => [x.name, x.value.trim()]));
      if (!v.model && !v.input && !v.output) continue;
      if (!v.model) throw new c.Problem('In einer Zeile fehlt das Modell.');
      try { list[v.model] = Object.fromEntries(['input', 'cached', 'output'].map((k) => [k, c.decimal(v[k] || (k === 'cached' ? v.input : ''), 6, k)])); } catch { throw new c.Problem(`Bitte prüfe die Preise von ${v.model}.`); }
    }
    await save({ ai_prices: list });
    reload();
  });
}

const rights = [['work', 'Tickets bearbeiten', 'Tickets anlegen und abarbeiten, eigene Zeiten, Material, Antworten, Arbeitsbericht. Tickets übernehmen, auch von Kollegen.'],
  ['plan', 'Disponieren', 'Eingang prüfen und annehmen, Personen zuordnen, Priorität, Fälligkeit und Kundentermine, Postfach.'],
  ['judge', 'Abrechenbarkeit entscheiden', 'Bei erledigten Tickets bestimmen, was berechnet wird. Zeiten anderer berichtigen.'],
  ['handover', 'Zusammenfassen und übergeben', 'Freigegebene Tickets zusammenfassen und ans Abrechnungssystem geben.'],
  ['catalog', 'Stammdaten pflegen', 'Kunden, Leistungen und Material anlegen und ändern.']];

async function roles(el) {
  const list = await api('GET', '/roles');
  const edit = (r) => dialog({
    title: r ? r.name : 'Neue Rolle', button: r ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', r?.name, { required: true, maxlength: 60 }), { required: true, wide: true })}<fieldset class="pk-group pk-form__wide"><legend>Darf</legend><div class="pk-stack">${rights.map(([id, label, text]) => check(`right:${id}`, label, r?.rights.includes(id), text))}</div></fieldset>`,
    save: async (f) => { await api(r ? 'PUT' : 'POST', r ? `/roles/${r.id}` : '/roles', { name: f.name, rights: rights.map(([id]) => id).filter((id) => f[`right:${id}`]) }); toast('Gespeichert.'); },
  });
  el.innerHTML = html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Rollen</h2><button type="button" class="pk-btn pk-btn--small" data-edit="">${icon('plus')} Neue Rolle</button></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Rollen</th><th>Darf</th><th>Benutzer</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
    ${list.map((r) => html`<tr><td><b>${r.name}</b></td><td data-label="Darf"><span>${r.id === 1 ? 'Alles, auch Einstellungen, KI, Benutzer und Rollen' : rights.filter(([id]) => r.rights.includes(id)).map(([, label]) => label).join(', ')}</span></td><td data-label="Benutzer">${r.users || '–'}</td><td class="pk-table__act">${r.id === 1 ? '' : html`<button type="button" class="pk-iconbtn" data-edit="${r.id}" aria-label="${r.name} bearbeiten">${icon('pencil')}</button>${r.users ? '' : html`<button type="button" class="pk-iconbtn pk-iconbtn--red" data-remove="${r.id}" aria-label="${r.name} löschen">${icon('trash')}</button>`}`}</td></tr>`)}</tbody></table></div></section>
    <p class="pk-help">Wer mehrere Rollen hat, darf alles, was eine davon erlaubt. Tickets lesen und Notizen schreiben dürfen alle.</p>`;
  el.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-edit]'), gone = e.target.closest('[data-remove]')?.dataset.remove;
    try {
      if (b && await edit(list.find((r) => String(r.id) === b.dataset.edit))) reload();
      if (gone && await window.pk95ui.confirm({ title: 'Rolle löschen?', text: 'Das lässt sich nicht rückgängig machen.', button: 'Löschen' })) { await api('DELETE', `/roles/${gone}`); toast('Gelöscht.'); reload(); }
    } catch (error) { oops(error); }
  });
}

const weekdays = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'];

async function response(el) {
  const { settings: s } = await api('GET', '/settings');
  el.innerHTML = html`${panel('Reaktionszeiten', html`<p class="pk-muted pk-form__wide">Neue Tickets bekommen eine Zeit, bis zu der jemand reagiert haben soll: mit einer Antwort an den Kunden, einem Termin oder indem jemand anfängt zu arbeiten.</p>
      ${check('sla_on', 'Reaktionszeiten überwachen', s.sla_on, 'Gilt für Tickets, die ab jetzt entstehen. Tickets aus Wartungsplänen haben keine.')}
      <fieldset class="pk-group pk-form__wide"><legend>Stunden bis zur Reaktion</legend><div class="pk-form">${slaFields(s.sla)}</div><p class="pk-help">Gezählt werden nur die Geschäftszeiten. Leer heißt: keine Frist. Kunden können eigene Zeiten haben, die gehen vor.</p></fieldset>
      ${field('Warnen (Minuten vorher)', input('sla_warn', s.sla_warn, { type: 'number', min: 0, max: 1440 }))}${check('notify_late', 'Aufs Handy melden', s.notify_late, 'Vor dem Ablauf und wenn die Zeit überschritten ist. Telegram oder ntfy richtest du unter Benachrichtigungen ein.')}`)}
    ${panel('Geschäftszeiten', html`<div class="pk-form__wide pk-stack">${weekdays.map((d, i) => html`<div class="tk-hours"><span>${d}</span><input class="pk-input" type="time" name="from:${i}" value="${s.hours[i].from}" aria-label="${d} von"><input class="pk-input" type="time" name="to:${i}" value="${s.hours[i].to}" aria-label="${d} bis"></div>`)}</div>
      <p class="pk-help pk-form__wide">Beide Felder leer heißt geschlossen.</p>${check('holidays', 'Bundesweite Feiertage sind frei', s.holidays, 'Feiertage einzelner Bundesländer trägst du unten ein.')}
      ${field('Weitere freie Tage', area('days_off', s.days_off.map(c.day).join('\n'), { rows: 4, placeholder: '24.12.2026\n31.12.2026' }), { wide: true, help: 'Ein Datum je Zeile.' })}`)}`;
  const [rules, times] = el.querySelectorAll('form');
  c.onSubmit(rules, (f) => save({ sla_on: f.sla_on, notify_late: f.notify_late, sla_warn: Number(f.sla_warn || 0), sla: slaValues(f) }));
  c.onSubmit(times, (f) => save({ holidays: f.holidays, hours: weekdays.map((_, i) => ({ from: f[`from:${i}`], to: f[`to:${i}`] })), days_off: f.days_off.split(/[\n,;]+/).map((d) => d.trim()).filter(Boolean).map((d) => { const m = d.match(/^(\d{1,2})\.(\d{1,2})\.(\d{4})$/); return m ? `${m[3]}-${m[2].padStart(2, '0')}-${m[1].padStart(2, '0')}` : d; }) }));
}

async function portal(el) {
  const { settings: s } = await api('GET', '/settings'), address = `${s.public_url || location.origin}/portal`;
  el.innerHTML = html`${panel('Kundenportal', html`<p class="pk-muted pk-form__wide">Kunden schreiben hier Anliegen, sehen den Stand ihrer Tickets und Termine, antworten und laden unterschriebene Arbeitsberichte herunter. Nicht zu sehen sind Notizen, Beschreibungen und Tickets anderer Kunden, Zeiten nur in unterschriebenen Arbeitsberichten.</p>
      ${check('portal_on', 'Kundenportal einschalten', s.portal_on, 'Ausgeschaltet kann sich dort niemand anmelden.')}
      ${field('Begrüßung', area('portal_text', s.portal_text, { rows: 3, maxlength: 2000, placeholder: 'Zum Beispiel: In dringenden Fällen rufen Sie uns bitte an: 030 5550100' }), { wide: true, help: 'Steht im Portal über den Tickets.' })}
      <div class="pk-note pk-form__wide"><div><b>Adresse: ${address}</b>Wer sich anmelden darf, legst du unter Kunden mit dem Schlüssel fest. Jede Person bekommt einen eigenen Link für ihr Passwort. Einzelne Tickets lassen sich beim Bearbeiten im Portal verbergen.</div></div>`)}`;
  c.onSubmit(el.querySelector('form'), async (f) => { await save(f); reload(); });
}

async function roads(el) {
  const { settings: s, map_key_set: isSet } = await api('GET', '/settings'), osm = s.map_kind === 'osm';
  const out = (href, text) => html`<a class="pk-link" href="${href}" target="_blank" rel="noopener">${text}</a>`;
  el.innerHTML = html`${panel('Fahrweg', html`<p class="pk-muted pk-form__wide">Im Ticket stehen dann Strecke, Fahrzeit und eine Karte, im Einsatzplan und unter „Mein Tag“, wann es loszufahren gilt.</p>
      ${check('map_on', 'Fahrweg anzeigen', s.map_on)}
      ${field('Start der Fahrten', input('map_start', s.map_start, { placeholder: s.company_address.replace(/\n+/g, ', ') || 'Straße 1, 12345 Ort' }), { wide: true, help: 'Leer heißt: die Anschrift deiner Firma. Bei mehreren Terminen am Tag zählt der Kunde davor.' })}
      ${field('Dienst', select('map_kind', [['osm', 'OpenStreetMap, ohne Schlüssel'], ['ors', 'openrouteservice, mit Schlüssel']], s.map_kind), { wide: true })}
      <div class="pk-form pk-form__wide" data-kind="osm"${osm ? '' : html` hidden`}>${field('E-Mail für Rückfragen der Dienste', input('map_mail', s.map_mail || s.smtp_from, { type: 'email' }), { wide: true, help: 'Die Dienste laufen ehrenamtlich und verlangen, dass sie jemanden erreichen. Sie steht mit dem Namen der App und dieser Adresse in jeder Anfrage.' })}
        <details class="pk-more pk-form__wide"><summary>${icon('chevron-down')}Adressen der Dienste</summary><div class="pk-form">${field('Adressen suchen (Nominatim)', input('map_find', s.map_find, { type: 'url' }), { wide: true })}${field('Wege berechnen (OSRM)', input('map_route', s.map_route, { type: 'url' }), { wide: true, help: 'Eigene Server gehen auch.' })}</div></details>
        <div class="pk-note pk-form__wide"><div><b>Regeln der Dienste</b>Adressen findet ${out('https://operations.osmfoundation.org/policies/nominatim/', 'Nominatim')} von OpenStreetMap, höchstens eine Anfrage je Sekunde. Den Weg rechnet der ${out('https://www.fossgis.de/arbeitsgruppen/osm-server/nutzungsbedingungen/', 'FOSSGIS e. V.')}, im Schnitt zehn Anfragen je Minute. Gewerblich ist das nur als Nebensache erlaubt, es gibt keine Garantie, und der Zugang kann entzogen werden. Die App hält die Höchstmenge ein und fragt jeden Weg nur alle 180 Tage. Für die Einhaltung der Regeln bist du verantwortlich.</div></div></div>
      <div class="pk-form pk-form__wide" data-kind="ors"${osm ? html` hidden` : ''}>${secret('map_key', 'Schlüssel', isSet, html`Kostenlos bei ${out('https://account.heigit.org/', 'openrouteservice')} vom HeiGIT in Heidelberg, bis zu 2.000 Wege am Tag.`)}${field('Adresse des Dienstes', input('map_url', s.map_url, { type: 'url' }), { help: 'Ein eigener openrouteservice geht auch, dann ohne Schlüssel.' })}</div>
      ${check('map_tiles', 'Karte einblenden', s.map_tiles, 'Die Kartenbilder lädt der Browser direkt bei OpenStreetMap, das dabei die IP-Adresse sieht. Ohne Häkchen erscheint nur die Linie des Wegs.')}
      <div class="pk-note pk-note--yellow pk-form__wide"><div><b>Was an die Dienste geht</b>Nur Anschriften und Koordinaten, ohne Namen und nie der Standort eurer Leute. Personenbezogene Daten verbieten sie. Setz deshalb bei Privatkunden im Kundenformular das Häkchen „Privatkunde“.</div></div>`,
  html`<button type="button" class="pk-btn pk-btn--plain" data-test>Prüfen</button>`)}`;
  const form = el.querySelector('form'), read = () => ({ ...c.values(form), map_key: form.elements.map_key.value });
  form.elements.map_kind.addEventListener('change', (e) => el.querySelectorAll('[data-kind]').forEach((x) => { x.hidden = x.dataset.kind !== e.target.value; }));
  tester(form, '/settings/check-map', read, (r) => r.exact ? { text: `Beide Dienste antworten und kennen den Start: ${r.start}` } : { bad: true, text: html`<b>Die Dienste antworten, finden aber nur den Ort</b>Prüfe Straße und Hausnummer: ${r.start}` });
  c.onSubmit(form, async () => { await save(read()); reload(); });
}

async function users(el) {
  const [list, all] = await Promise.all([api('GET', '/users'), api('GET', '/roles')]);
  const edit = (u) => dialog({
    title: u ? u.name : 'Neuer Benutzer', button: u ? 'Speichern' : 'Anlegen',
    body: html`${field('Name', input('name', u?.name, { required: true }), { required: true })}${field('Benutzername', input('login', u?.login, { required: true, autocomplete: 'off', autocapitalize: 'none' }), { required: true })}
      <fieldset class="pk-group pk-form__wide"><legend>Rollen</legend><div class="pk-stack">${all.map((r) => check(`role:${r.id}`, r.name, u ? u.roles.includes(r.id) : r.id === 2))}</div></fieldset>
      ${field(u ? 'Neues Passwort' : 'Passwort', (id) => html`<div class="pk-inputwrap"><input class="pk-input" id="${id}" name="password" type="password" autocomplete="new-password"${u ? '' : html` required`}><button type="button" class="pk-iconbtn" data-pk-password aria-pressed="false" aria-label="Passwort anzeigen">${icon('eye')}</button></div>`, { required: !u, wide: true, help: u ? 'Leer lassen, um das alte zu behalten.' : 'Mindestens 10 Zeichen.' })}
      ${u ? check('active', 'Aktiv', u.active, 'Gesperrte Benutzer werden sofort abgemeldet. Ihre Zeiten bleiben.') : ''}`,
    save: async (f, d) => { await api(u ? 'PUT' : 'POST', u ? `/users/${u.id}` : '/users', { name: f.name, login: f.login, active: f.active, roles: all.map((r) => r.id).filter((id) => f[`role:${id}`]), password: d.querySelector('[name=password]').value }); toast('Gespeichert.'); },
  });
  el.innerHTML = html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Benutzer</h2><button type="button" class="pk-btn pk-btn--small" data-id="">${icon('plus')} Neuer Benutzer</button></div><div class="pk-tablewrap"><table class="pk-table pk-table--stack"><thead><tr><th>Name</th><th>Rolle</th><th>Status</th><th><span class="pk-sr">Aktionen</span></th></tr></thead><tbody>
    ${list.map((u) => html`<tr class="${u.active ? '' : 'pk-table__off'}"><td><b>${u.name}</b><small>${u.login}</small></td><td data-label="Rollen">${u.role_names.join(', ')}</td><td data-label="Status">${u.active ? html`<span class="pk-badge pk-badge--green">Aktiv</span>` : html`<span class="pk-badge">Gesperrt</span>`}</td><td class="pk-table__act"><button type="button" class="pk-iconbtn" data-work="${u.id}" aria-label="Arbeitszeiten von ${u.name}" data-pk-tip="Arbeitszeiten">${icon('clock')}</button><button type="button" class="pk-iconbtn" data-id="${u.id}" aria-label="${u.name} bearbeiten">${icon('pencil')}</button></td></tr>`)}</tbody></table></div></section>`;
  el.addEventListener('click', async (e) => {
    const w = e.target.closest('[data-work]');
    if (w) { try { await editHours(list.find((u) => String(u.id) === w.dataset.work)); } catch (error) { oops(error); } return; }
    const b = e.target.closest('[data-id]');
    if (b) try { if (await edit(list.find((u) => String(u.id) === b.dataset.id))) reload(); } catch (error) { oops(error); }
  });
}

async function account(el) {
  const secretField = (name, label, auto, help) => field(label, (id) => html`<div class="pk-inputwrap"><input class="pk-input" id="${id}" name="${name}" type="password" autocomplete="${auto}" required><button type="button" class="pk-iconbtn" data-pk-password aria-pressed="false" aria-label="Passwort anzeigen">${icon('eye')}</button></div>`, { required: true, help });
  const problem = passkeyProblem(), [keys, feed] = await Promise.all([api('GET', '/account/passkeys'), api('GET', '/account/calendar')]);
  el.innerHTML = html`<section class="pk-panel pk-panel--flush"><div class="pk-panel__head"><h2 class="pk-panel__title">Passkeys</h2>${problem ? '' : html`<button type="button" class="pk-btn pk-btn--small" data-add>${icon('plus')} Passkey hinzufügen</button>`}</div>
      ${problem ? html`<div class="pk-pad"><div class="pk-note pk-note--yellow"><div>${problem}</div></div></div>` : ''}
      ${keys.items.length ? html`<ul class="pk-list pk-list--icons">${keys.items.map((k) => html`<li><span class="pk-list__icon">${icon('key')}</span><span class="pk-list__name">${k.name}<small>${k.used ? `Zuletzt benutzt: ${c.when(k.used)}` : 'Noch nicht benutzt'} · ${k.host}</small></span><button type="button" class="pk-iconbtn pk-iconbtn--red" data-remove="${k.id}" aria-label="${k.name} entfernen">${icon('trash')}</button></li>`)}</ul>` : problem ? '' : c.empty('key', 'Noch kein Passkey', 'Melde dich mit Fingerabdruck, Gesicht oder Geräte-PIN an statt mit dem Passwort.')}
      ${keys.items.length || keys.only ? html`<div class="pk-panel__foot"><span><b>${keys.only ? 'Nur mit Passkey' : 'Passwort genügt noch'}</b><br>${keys.only ? 'Wer dein Passwort kennt, kommt damit allein nicht hinein.' : 'Sicherer ist es, wenn das Passwort allein nicht mehr reicht.'}</span><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-only>${keys.only ? 'Passwort wieder erlauben' : 'Nur noch Passkey erlauben'}</button></div>` : ''}</section>
    ${panel('Passwort ändern', html`${secretField('old', 'Bisheriges Passwort', 'current-password')}${secretField('new', 'Neues Passwort', 'new-password', 'Mindestens 10 Zeichen. Andere Geräte werden abgemeldet.')}`)}
    <section class="pk-panel pk-stack"><div class="pk-panel__head" style="margin: 0"><h2 class="pk-panel__title">Einsatzplan im Kalender</h2>${feed.on ? html`<span class="pk-badge pk-badge--green">Eingerichtet</span>` : ''}</div>
      <p class="pk-muted">Abonniere deine Termine in deinem Kalender auf Handy oder Computer. Er holt sich Änderungen von selbst, je nach Programm alle paar Minuten bis Stunden. Kundennamen und Adressen stehen dann auch dort.</p>
      <label class="pk-check"><input type="checkbox" data-feed-all${feed.all ? html` checked` : ''}><span>Termine aller Kollegen<small>Sonst nur deine eigenen und deine Abwesenheiten.</small></span></label>
      <div data-feed></div><div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain" data-feed-new>${feed.on ? 'Neue Adresse erstellen' : 'Adresse erstellen'}</button>${feed.on ? html`<button type="button" class="pk-btn pk-btn--plain" data-feed-off>Abo beenden</button>` : ''}</div></section>`;
  el.querySelector('[data-feed-new]').addEventListener('click', async () => {
    if (feed.on && !await window.pk95ui.confirm({ title: 'Neue Adresse erstellen?', text: 'Die bisherige gilt dann sofort nicht mehr.', button: 'Erstellen', tone: 'blue' })) return;
    try {
      const { url } = await api('POST', '/account/calendar', { all: el.querySelector('[data-feed-all]').checked });
      feed.on = true;
      el.querySelector('[data-feed]').innerHTML = html`<div class="pk-note pk-note--green"><div><b>Diese Adresse im Kalender abonnieren</b>iPhone: Einstellungen, Apps, Kalender, Kalenderaccounts, Account hinzufügen, Andere, Kalenderabo. Mac: Kalender, Ablage, Neues Kalenderabonnement. Sie wird nur jetzt gezeigt. Wer sie kennt, sieht die Termine.<br><span class="pk-mono pk-break--any">${url}</span></div><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-pk-copy="${url}">Kopieren</button></div>`;
    } catch (error) { oops(error); }
  });
  el.querySelector('[data-feed-off]')?.addEventListener('click', async () => { try { await api('DELETE', '/account/calendar'); toast('Das Abo ist beendet.'); reload(); } catch (error) { oops(error); } });
  const form = el.querySelector('form');
  c.onSubmit(form, async () => { await api('POST', '/account/password', { old: form.elements.old.value, new: form.elements.new.value }); form.reset(); toast('Passwort geändert.'); });
  const again = async (ok) => { if (ok) reload(); };
  el.querySelector('[data-add]')?.addEventListener('click', () => dialog({
    title: 'Passkey hinzufügen', button: 'Weiter', body: html`${field('Name', input('name', deviceName(), { required: true, maxlength: 64 }), { required: true, wide: true, help: 'Damit du ihn wiedererkennst.' })}${secretField('password', 'Dein Passwort', 'current-password', `Danach fragt der Browser, wo der Passkey gespeichert werden soll. Er gilt für ${location.hostname}.`)}`,
    save: async (f, d) => {
      const o = await api('POST', '/account/passkeys/begin', { name: f.name, password: d.querySelector('[name=password]').value });
      await api('POST', '/account/passkeys', { id: o.id, credential: await createPasskey(o.options) });
      toast('Passkey eingerichtet.');
    },
  }).then(again).catch(oops));
  el.querySelector('[data-only]')?.addEventListener('click', () => dialog({
    title: keys.only ? 'Passwort wieder erlauben' : 'Nur noch Passkey erlauben', button: keys.only ? 'Erlauben' : 'Einschalten',
    body: html`<p class="pk-form__wide">${keys.only ? 'Danach genügt zum Anmelden wieder das Passwort.' : 'Danach kommst du nur noch mit einem Passkey hinein. Verlierst du alle, setzt ein anderer Administrator dein Passwort neu, oder du nutzt den Befehl reset-login auf dem Server.'}</p>${secretField('password', 'Dein Passwort', 'current-password')}`,
    save: async (f, d) => { await api('PUT', '/account/passkey-only', { on: !keys.only, password: d.querySelector('[name=password]').value }); toast('Gespeichert.'); },
  }).then(again).catch(oops));
  el.addEventListener('click', async (e) => {
    const id = e.target.closest('[data-remove]')?.dataset.remove;
    if (id && await window.pk95ui.confirm({ title: 'Passkey entfernen?', text: 'Anmelden geht damit dann nicht mehr. Auf dem Gerät musst du ihn selbst löschen.', button: 'Entfernen' })) try { await api('DELETE', `/account/passkeys/${id}`); toast('Entfernt.'); reload(); } catch (error) { oops(error); }
  });
}
