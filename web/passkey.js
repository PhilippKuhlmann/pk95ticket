// Passkeys in the browser. The API carries binary values as base64url.
import { Problem } from './core.js';

/** Why passkeys cannot work here, '' if they can. */
export function passkeyProblem() {
  const h = location.hostname;
  if (/^[\d.]+$/.test(h) || h.startsWith('[')) return 'Passkeys brauchen einen Hostnamen, diese Seite ist über eine IP-Adresse geöffnet.';
  if (!window.isSecureContext) return 'Passkeys gehen nur über HTTPS.';
  return window.PublicKeyCredential && navigator.credentials ? '' : 'Dieser Browser unterstützt keine Passkeys.';
}
const enc = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const dec = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
const list = (l) => (l || []).map((c) => ({ ...c, id: dec(c.id) }));
const base = (c, response) => ({ id: c.id, rawId: enc(c.rawId), type: c.type, clientExtensionResults: {}, response });
function fail(e) {
  throw new Problem({
    NotAllowedError: 'Abgebrochen, oder es wurde kein passender Passkey gefunden.', AbortError: 'Abgebrochen.',
    InvalidStateError: 'Auf diesem Gerät gibt es schon einen Passkey für dieses Konto.', SecurityError: 'Der Browser lässt Passkeys für diese Adresse nicht zu.',
    NotSupportedError: 'Dieses Gerät unterstützt keine passenden Passkeys.',
  }[e.name] || 'Der Browser konnte den Passkey nicht benutzen.');
}
export async function createPasskey(o) {
  const c = await navigator.credentials.create({ publicKey: { ...o, challenge: dec(o.challenge), user: { ...o.user, id: dec(o.user.id) }, excludeCredentials: list(o.excludeCredentials) } }).catch(fail);
  return base(c, { clientDataJSON: enc(c.response.clientDataJSON), attestationObject: enc(c.response.attestationObject), transports: c.response.getTransports?.() || [] });
}
export async function usePasskey(o) {
  const c = await navigator.credentials.get({ publicKey: { ...o, challenge: dec(o.challenge), allowCredentials: list(o.allowCredentials) } }).catch(fail), r = c.response;
  return base(c, { clientDataJSON: enc(r.clientDataJSON), authenticatorData: enc(r.authenticatorData), signature: enc(r.signature), userHandle: r.userHandle ? enc(r.userHandle) : '' });
}
export const deviceName = () => ([[/iPhone/, 'iPhone'], [/iPad/, 'iPad'], [/Android/, 'Android'], [/Windows/, 'Windows-PC'], [/Mac/, 'Mac'], [/Linux/, 'Linux-PC']].find(([re]) => re.test(navigator.userAgent)) || [0, ''])[1];
