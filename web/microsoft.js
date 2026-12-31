// Settings, Microsoft 365: the way into mailboxes over Microsoft Graph, by an app of the company or by a person who signs in.
import * as c from './core.js';
import { reload } from './tickets.js';
const { html, icon, api, field, input, select, toast, oops } = c;

const ways = [['app', 'App-Zugang der Firma'], ['person', 'Mit einem Konto anmelden']];

/** Shows of a form only what belongs to the way chosen in a field. */
export function bindVia(form, name) {
  const show = () => form.querySelectorAll('[data-via]').forEach((x) => { x.hidden = !x.dataset.via.split(' ').includes(form.elements[name].value); });
  form.elements[name].addEventListener('change', show);
  show();
}

/** What the page of the mailbox says about the connection. */
export const connection = (s, ready, what) => {
  const link = html`<a class="pk-link" href="/settings/microsoft">Einstellungen → Microsoft 365</a>`;
  if (!ready) return html`<div class="pk-note pk-note--yellow pk-form__wide"><div><b>Noch nicht verbunden</b>Richte zuerst die Verbindung unter ${link} ein.</div></div>`;
  return html`<p class="pk-help pk-form__wide">${s.graph_sign_in === 'person' ? html`${what} wird mit dem Konto <b>${s.graph_account}</b>.` : `${what} wird über den App-Zugang der Firma.`} Ändern kannst du das unter ${link}.</p>`;
};
export const connected = (d) => Boolean(d.settings.graph_tenant && d.settings.graph_client && (d.settings.graph_sign_in === 'person' ? d.settings.graph_account : d.graph_secret_set));

const guide = (steps) => html`<details class="tk-guide pk-form__wide"><summary>Von Hand einrichten</summary><ol>${steps.map((x) => html`<li>${x}</li>`)}</ol></details>`;
const register = html`Öffne <a class="pk-link" href="https://entra.microsoft.com" target="_blank" rel="noopener">entra.microsoft.com</a> und leg unter <b>App-Registrierungen</b> eine neue an, zum Beispiel „PK95 Ticket“.`;

/** Shows a code to type in at Microsoft and waits until that has happened. Returns the last answer, undefined if the page has gone. */
async function withCode(place, path, body, over) {
  const v = await api('POST', path, body);
  place.innerHTML = html`<div class="pk-note" role="status"><div><b>Gib diesen Code bei Microsoft ein</b><p class="tk-signin pk-mono">${v.code}</p><div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-pk-copy="${v.code}">Code kopieren</button><a class="pk-btn pk-btn--small" href="${v.url}" target="_blank" rel="noopener">${icon('external')} Microsoft öffnen</a></div><span class="pk-help">Er gilt ${v.minutes} Minuten. Lass diese Seite so lange offen, sie merkt von selbst, wenn du fertig bist.</span></div></div>`;
  while (place.isConnected) {
    await new Promise((done) => setTimeout(done, 3000));
    if (!place.isConnected) return undefined;
    const r = await api('GET', path);
    if (over(r)) return r;
    if (r.making) place.innerHTML = html`<div class="pk-note" role="status"><span class="pk-spinner"></span><div><b>Der Zugang wird eingerichtet</b>Das dauert bis zu einer Minute.</div></div>`;
  }
  return undefined;
}

const quoted = (s) => s.replaceAll("'", "''");
/** What an administrator of Exchange has to run so that the app gets at our mailboxes only. */
const limits = (s) => { const boxes = [...new Set([s.mail_box, s.smtp_from].filter(Boolean).map((x) => x.toLowerCase()))], filter = (boxes.length ? boxes : ['support@example.com']).map((x) => `PrimarySmtpAddress -eq '${quoted(x)}'`).join(' -or '); return `Connect-ExchangeOnline
New-ServicePrincipal -AppId ${s.graph_client} -ObjectId ${s.graph_object} -DisplayName "PK95 Ticket"
New-ManagementScope -Name "PK95 Ticket" -RecipientRestrictionFilter "${filter}"
New-ManagementRoleAssignment -App ${s.graph_object} -Role "Application Mail.Read" -CustomResourceScope "PK95 Ticket"
New-ManagementRoleAssignment -App ${s.graph_object} -Role "Application Mail.Send" -CustomResourceScope "PK95 Ticket"`; };

const setup = (s) => html`<section class="pk-panel" data-setup><div class="pk-panel__head"><h2 class="pk-panel__title">${s.graph_object ? 'Von PK95 Ticket eingerichtet' : 'Automatisch einrichten'}</h2></div><form class="pk-form">
  ${s.graph_object ? html`<div class="pk-note pk-note--green pk-form__wide"><div><b>Die App „PK95 Ticket“ ist bei Microsoft angelegt</b>${s.graph_expires ? ` Ihr Schlüssel gilt bis zum ${c.day(s.graph_expires)}. Danach richtest du sie hier noch einmal ein, 30 Tage vorher erinnert dich die Übersicht.` : ''} Bis Microsoft sie überall kennt, können ein paar Minuten vergehen.</div></div>` : html`<p class="pk-muted pk-form__wide">Melde dich einmal als <b>globaler Administrator</b> deiner Firma an. PK95 Ticket legt dann bei Microsoft die App, ihre Berechtigungen und den geheimen Schlüssel selbst an. Deine Anmeldung wird danach vergessen.</p>`}
  ${s.graph_object && s.graph_limited ? html`<div class="pk-form__wide"><span class="pk-label">Jetzt noch in Exchange freigeben</span><p class="pk-help">Die App darf bisher in kein Postfach. Führ das in der PowerShell als Exchange-Administrator aus. Prüf vorher die Adresse in der dritten Zeile.</p><pre class="tk-command">${limits(s)}</pre><div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-pk-copy="${limits(s)}">Befehle kopieren</button></div></div>` : ''}
  <details class="tk-guide pk-form__wide"${s.graph_object ? '' : html` open`}><summary>${s.graph_object ? 'Noch einmal einrichten, zum Beispiel für einen neuen Schlüssel' : 'Was soll eingerichtet werden?'}</summary><div class="pk-stack">
    ${c.check('read', 'Support-Postfach abrufen', true)}${c.check('send', 'Antworten verschicken', true)}
    ${field('Welche Postfächer?', select('limited', [['', 'Alle Postfächer der Firma'], ['1', 'Nur die, die ich danach in Exchange freigebe']], s.graph_limited ? '1' : ''), { help: html`<span data-via="">Läuft sofort. Technisch darf die App damit in <b>jedes</b> Postfach der Firma sehen und mit jeder Adresse senden. PK95 Ticket nimmt nur die, die du unter Postfach einträgst.</span><span data-via="1">Sicherer. Das kann PK95 Ticket nicht allein: Trag zuerst unter Postfach die Adressen ein. Du bekommst danach fünf fertige Befehle für die PowerShell.</span>` })}
    <p class="pk-help">Bei der Anmeldung zeigt Microsoft den Namen <b>Microsoft Graph Command Line Tools</b>. Das ist Microsofts eigenes Werkzeug für Administratoren, darüber wird die App angelegt.</p></div></details>
  <div class="pk-form__wide" data-code></div><div class="pk-actions pk-actions--end pk-form__wide"><button type="submit" class="pk-btn${s.graph_object ? ' pk-btn--plain' : ''}">${icon('user')} ${s.graph_object ? 'Noch einmal anmelden' : 'Als Administrator anmelden'}</button></div></form></section>`;

export async function microsoft(el, { panel, secret, save, tester }) {
  const d = await api('GET', '/settings'), s = d.settings;
  el.innerHTML = html`${s.graph_sign_in === 'app' ? setup(s) : ''}${panel(s.graph_sign_in === 'app' ? 'Verbindung' : 'Microsoft 365', html`<p class="pk-muted pk-form__wide">Für Postfächer bei Microsoft: E-Mails abrufen und Antworten verschicken, über Microsoft Graph. Danach wählst du unter <a class="pk-link" href="/settings/mailbox">Postfach</a>, was darüber laufen soll.</p>
      ${field('Zugang', select('graph_sign_in', ways, s.graph_sign_in), { wide: true, help: html`<span data-via="app">Für Firmen. Geht auch für gemeinsame Postfächer wie support@firma.de. Ein Administrator des Mandanten muss zustimmen.</span><span data-via="person">Für ein einzelnes Postfach, auch ein privates Konto bei Outlook.com. Du meldest dich einmal bei Microsoft an.</span>` })}
      <div class="pk-form__wide" data-via="app">${guide([register, html`Kopier von der Übersicht die <b>Verzeichnis-ID</b> und die <b>Anwendungs-ID</b> hierher.`, html`Unter <b>API-Berechtigungen</b> füg bei Microsoft Graph als <b>Anwendungsberechtigung</b> <span class="tk-code">Mail.Read</span> zum Abrufen und <span class="tk-code">Mail.Send</span> zum Verschicken hinzu. Dann <b>Administratorzustimmung erteilen</b>.`, html`Unter <b>Zertifikate & Geheimnisse</b> leg einen geheimen Clientschlüssel an und trag seinen <b>Wert</b> hier ein. Er läuft ab, merk dir das Datum.`, html`<b>Wichtig:</b> So darf die App in <b>alle</b> Postfächer der Firma. Soll sie nur in eines, richte sie oben automatisch ein und wähl „Nur die, die ich freigebe“.`])}</div>
      <div class="pk-form__wide" data-via="person">${guide([html`${register} Wähl bei den Kontotypen auch persönliche Microsoft-Konten, wenn es um ein privates geht.`, html`Kopier von der Übersicht die <b>Anwendungs-ID</b> hierher. Als Mandant trag für ein Firmenkonto die <b>Verzeichnis-ID</b> ein, für ein privates <span class="tk-code">consumers</span>.`, html`Schalte unter <b>Authentifizierung</b> die Option <b>Öffentliche Clientflows zulassen</b> ein. Ein geheimer Schlüssel ist nicht nötig.`, html`Speichern, dann hier auf <b>Bei Microsoft anmelden</b>.`])}</div>
      ${field('Mandant (Verzeichnis-ID)', input('graph_tenant', s.graph_tenant, { autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false' }))}${field('Anwendungs-ID (Client)', input('graph_client', s.graph_client, { autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false' }))}
      <div class="pk-form__wide" data-via="app">${secret('graph_secret', 'Geheimer Clientschlüssel (Wert)', d.graph_secret_set)}</div>`,
    html`<button type="button" class="pk-btn pk-btn--plain" data-test data-via="app">Verbindung prüfen</button>`)}
    ${s.graph_sign_in === 'person' ? html`<section class="pk-panel" data-person><div class="pk-panel__head"><h2 class="pk-panel__title">Angemeldetes Konto</h2></div><div class="pk-stack">${s.graph_account ? html`<p><b>${s.graph_account}</b></p><p class="pk-help">PK95 Ticket darf E-Mails dieses Kontos lesen und in seinem Namen verschicken. Ganz entziehen kannst du das auch in deinem Microsoft-Konto.</p>` : html`<p class="pk-muted">Es ist noch niemand angemeldet.</p>`}
      <div data-code></div><div class="pk-actions pk-actions--end">${s.graph_account ? html`<button type="button" class="pk-btn pk-btn--plain" data-leave>Abmelden</button>` : ''}<button type="button" class="pk-btn" data-begin${s.graph_client && s.graph_tenant ? '' : html` disabled`}>${icon('user')} ${s.graph_account ? 'Neu anmelden' : 'Bei Microsoft anmelden'}</button></div></div></section>` : ''}`;
  const form = el.querySelector('form:not([data-setup] form)'), read = () => ({ ...c.values(form), graph_secret: form.elements.graph_secret.value });
  bindVia(form, 'graph_sign_in');
  tester(form, '/settings/check-microsoft', read, () => ({ text: html`<b>Die Anmeldung klappt</b>Ob die App in dein Postfach darf, zeigen die Tests unter Postfach.` }));
  c.onSubmit(form, async () => { await save(read()); reload(); });
  const make = el.querySelector('[data-setup] form');
  if (make) {
    bindVia(make, 'limited');
    const button = make.querySelector('[type=submit]'), place = make.querySelector('[data-code]');
    c.onSubmit(make, async (f) => {
      try {
        const r = await withCode(place, '/microsoft/setup', { read: f.read, send: f.send, limited: f.limited === '1' }, (x) => x.done);
        if (r) { toast('Eingerichtet.'); reload(); }
      } catch (error) { place.innerHTML = ''; button.disabled = false; throw error; }
    });
  }
  const person = el.querySelector('[data-person]');
  if (!person) return;
  const place = person.querySelector('[data-code]');
  person.addEventListener('click', async (e) => {
    const begin = e.target.closest('[data-begin]'), leave = e.target.closest('[data-leave]');
    try {
      if (leave && await window.pk95ui.confirm({ title: 'Von Microsoft abmelden?', text: 'E-Mails werden dann nicht mehr abgerufen und Antworten nicht mehr darüber verschickt.', button: 'Abmelden' })) {
        await api('DELETE', '/microsoft/signin');
        toast('Abgemeldet.');
        reload();
      }
      if (!begin) return;
      begin.disabled = true;
      const r = await withCode(place, '/microsoft/signin', undefined, (x) => x.account);
      if (r) { toast(`Angemeldet als ${r.account}.`); reload(); }
    } catch (error) { place.innerHTML = ''; if (begin) begin.disabled = false; oops(error); }
  });
}
