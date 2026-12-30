// The arithmetic of the dashboard: tiles {key, x, y, w, h} in twelve columns, never one over another.
export const columns = 12;
const least = { w: 2, h: 2 }, most = 40;

const hit = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/** Keeps a tile inside the grid. */
export const inside = (t) => {
  const w = Math.min(columns, Math.max(least.w, Math.round(t.w))), h = Math.min(most, Math.max(least.h, Math.round(t.h)));
  return { ...t, w, h, x: Math.min(columns - w, Math.max(0, Math.round(t.x))), y: Math.max(0, Math.round(t.y)) };
};

/** Lets all tiles move up as far as they can. first: the key of the one that is held; it goes before those it lies on. */
export function settle(list, first) {
  const done = [];
  for (const t of [...list].sort((a, b) => a.y - b.y || (b.key === first) - (a.key === first) || a.x - b.x)) {
    const now = { ...t };
    while (done.some((d) => hit(d, now))) now.y++;
    while (now.y > 0 && !done.some((d) => hit(d, { ...now, y: now.y - 1 }))) now.y--;
    done.push(now);
  }
  return done;
}

/** The list with one tile changed: where it is dropped, the others make room. */
export const change = (list, key, to) => settle(list.map((t) => t.key === key ? inside({ ...t, ...to }) : t), key);

/** The first place where a tile of this size fits. */
export function free(list, w, h) {
  for (let y = 0; ; y++) for (let x = 0; x + w <= columns; x++) if (!list.some((t) => hit(t, { x, y, w, h }))) return { x, y, w, h };
}

/** From top to bottom, as on a phone. */
export const reading = (list) => [...list].sort((a, b) => a.y - b.y || a.x - b.x);

/** The keys in their order on a phone: as somebody has put them there, what is new comes last. */
export const sequence = (list, phone) => {
  const all = reading(list).map((t) => t.key), kept = (phone || []).filter((k) => all.includes(k));
  return [...kept, ...all.filter((k) => !kept.includes(k))];
};
