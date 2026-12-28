# PK95 Ticket

Ticket system for IT service providers. Single Go binary, SQLite, embedded vanilla-JS SPA in the PK95 Design.
Features and rules for users: `README.md` (German, keep current).

- Tests: `make test`; static checks: `make check`. Demo: `.claude/launch.json` → `ticket-demo` (port 8097).
- Code is English (identifiers, comments, routes, JSON keys, logs); only user-facing texts are German.
- `internal/billing` is pure arithmetic: cents, thousandths, minutes. Interval: customer > service > general.
- `internal/store`: one connection; inside `tx` use only the `*sql.Tx`. Change the schema by appending to `migrations`.
  Everything that changes a ticket goes through `edit`, which refuses billed tickets.
- `internal/inbox`: a mail is stored together with the mailbox cursor, then processed. It always ends as a ticket,
  in a ticket, or visibly sorted out. `internal/ai`: the answer is untrusted, every field is checked; the customer
  comes from the sender's address, never from the model.
- `internal/api`: every route names who may call it. Changing requests need the header `X-PK95: 1`.
  A stored secret is never sent to a server other than the one it was entered for.
- `web/`: `html\`…\`` in `core.js` escapes every value; never build HTML another way. `web/ui` is an unchanged copy
  of `~/code/pk95design/ui`. Avoid the package's attribute names (`data-hint`, `data-state` …) for own purposes.
