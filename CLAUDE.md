# PK95 Ticket

Ticket system for IT service providers. Single Go binary, SQLite, embedded vanilla-JS SPA in the PK95 Design.
Features and rules for users: `README.md` (German, keep current).

- Tests: `make test`; static checks: `make check`. Demo: `.claude/launch.json` → `ticket-demo` (port 8097).
- Code is English (identifiers, comments, routes, JSON keys, logs); only user-facing texts are German.
- No money in this app, by decision of the owner: another system writes the invoices. Only what the AI costs is shown.
- `internal/billing` is pure arithmetic: minutes and thousandths. Interval: customer > service > general.
- `internal/store`: one connection; inside `tx` use only the `*sql.Tx`. Change the schema by appending to `migrations`.
  Everything that changes a ticket goes through `edit`, which refuses billed tickets.
- `internal/inbox`: a mail is stored together with the mailbox cursor, then processed. It always ends as a ticket,
  in a ticket, or visibly sorted out. `internal/ai`: the answer is untrusted, every field is checked; the customer
  comes from the sender's address, never from the model.
- `internal/assist` is the only way to the AI: it checks whether a use is on, picks the model and logs every call with
  its cost, also failed ones. A new use = constant in `store`, entry in `assist.Tasks`, prompt and parser in
  `ai/tasks.go`, method in `assist`. Internal notes and working hours never go to the AI; what
  was done (the texts of the times) only for solving and summing up, similar tickets without their customer.
- `internal/outbox` sends only what a person has just sent; no automatic mails to customers. What the customer wrote goes back below an
  answer (`Quote`), by itself only to its sender; the history names it and does not repeat it.
- `internal/graph` (from PK95 DMS): Microsoft 365, by an app with a secret or by a person who typed in a code (`api/microsoft.go`). `Server.send` picks the way out; the
  mail is the same MIME as over SMTP, so thread and attachments stay. `inbox/graph.go` fetches by a delta query for `created` and only reads. There is one `Client` for all
  (`Worker.Graph`): Microsoft changes the long token of a person with each use, `Keep` it first. Only the server says who signed in and what it made (`GraphAccount`,
  `GraphObject`); secret and long token belong to one tenant and app. The token goes to `Client.API` only (`ours`), also with links Graph gives us, and no redirect is
  followed. `Settings.Mailbox` and `Sender` are our addresses. `graphtest` plays Microsoft; what it does was read in the docs, not seen for real yet.
- What the AI was asked and answered (`ai_texts`) is customer data: administrators only, gone after `ai_keep` days and with
  its ticket.
- A ticket gets its number when it is made (`store/numbers.go`, `tickets.number`) and keeps it: customers answer with it. The settings
  only say what new ones look like. Never compute a number from the id, never use one twice (`ticket.last`, `ticket.count`).
- A prompt is `Rules` (built in, the owner may replace them: `AITask.Base`) and `Fixed` (protection and form of the answer,
  always last, never editable). Whatever a parser needs belongs into `Fixed`.
- Cost of the AI: billionths of a euro; prices: millionths of a euro per million tokens; unknown is null, never 0.
- Rights, not roles, are checked (`store.Right…`, `User.Can`, in the browser `can()`); a role is a set of them, only role 1
  has `admin`. A new route needs a line in `TestRights`. Technicians never decide what is charged: the server ignores
  `billable` from them. They choose services from the catalog and never change one (`reviewers`).
- A done ticket is judged (`charge`), then joined with others into a hand-over. Everything that goes through `edit` resets
  the decision. Numbers of hand-overs are never used twice.
- Portal (`internal/api/portal.go`, `store/contacts.go`, `web/portal.*`): for strangers. A `Contact` is never a `User`; own
  tables, cookie and routes (`s.portal`). Every ticket goes through `theirs`, every answer is put together field by field:
  never send a store type out. New things in a ticket stay inside until `TestPortalKeepsSecrets` says otherwise.
- A `Person` (`store/persons.go`, `web/persons.js`) is a name in our address book, any number for a customer; a `Contact` has access to the portal.
  `Persons` shows both and the main one of the customer. A ticket keeps name, address and phone as text.
- A merged ticket stays as an empty row (`merged_into`): `unlocked` refuses it, lists and numbers leave it out, answers to its
  number go to the other. A new table with a `ticket_id` belongs into `Merge`.
- `GET /api/calendar/{token}` is the only page of a user without a session: read only, a token of its own, only its hash is kept.
- A conversation about a solution (`store/chat.go`) hangs on its `ai` entry of the history; question and answer are stored
  together. The model gets it as turns after the ticket (`Prompt.Turns`), the first one its own suggestion. Its summary is
  the text of the entry (`chat_summed`: up to which message); one that is marked as solved counts as work in similar tickets.
  Files attached there (`files.chat_id`) belong to the entry and go with it; `assist.Turns` decides what still goes along,
  what does not is named to the model. `ai.Read` says what it can read: PNG, JPEG, text.
- `tickets.snooze` (a day) means it rests: open lists and counts leave it out, a search, the list of one customer and
  `asleep` have it. Only `wake` ends it (`WakeTickets` by the clock, `attention` when the customer writes); response times go on.
- `suggestions.kind`: `ask` (details are missing) or `remind` (the customer does not answer: status waiting, our mail is the
  last word; `tickets.reminded` = the mail it was about, so each is looked at once).
- `AddNoteTo` finds who is addressed by @Name (`Mentioned`) and tells them (`mentions`). `Search` (`store/search.go`) looks through
  all texts; a new table with texts of a ticket belongs into `everything`. `fold()` is ours: SQLite's LIKE does not know ä/Ä.
- A call (`web/call.js`, `api/day.go`) stays in the browser (`localStorage`) until it is saved with `AddCall`; the draft stores nothing.
- A project (`store/projects.go`) is for us only: the portal knows nothing of it. All its tickets belong to its customer; who
  changes the customer of a ticket takes it out (`leaveProject`).
- "Mein Tag" (`web/day.js`) is made of tiles. Who has not arranged anything sees two columns, everybody else a grid of twelve (`users.layout`,
  arithmetic in `web/grid.js`, arranging in `web/tiles.js`). A new tile goes into `tiles`: it shows up at its usual place in the two columns, with
  `extra` only for those who take it. Own tiles (`own:…`) are described in the layout; the server checks source, filter and colour. A tile
  decides by its own width (`@container tile`) how it looks.
- The trash (`store/trash.go`): a deleted ticket leaves all tables and lies in `trash` in one piece, so nothing can show it. A new table that
  belongs to a ticket goes into `theirRows`, `pointTo` or `notKept` (`TestTrashKnowsEveryTable`); an id kept outside of a foreign key needs a
  line in `Restore`.
- What a customer gets to see of a month (`CustomerMonth`) leaves out hidden tickets and our notes; hours of others (`monthHours`): `RightJudge`.
- `ticket_after` (`store/order.go`): what comes before a ticket of a project. Until that is done it rests with `snooze` = `after`, so all that
  treats resting tickets does it right. `follow` alone wakes them and tidies up; call it wherever a ticket may end or leave its project.
- `appointments.kind`: `visit` (agreed with the customer) or `work` (reserved time). Work never reaches the portal, a mail or
  the AI and is no reaction. Who does not plan may only reserve own time (`mayPlan`).
- `users.hours` (`store/workdays.go`): the working hours with a break. `Workdays` compares them with the times; only the past has
  gaps. There is one calendar (`web/week.js`): plans, times and gaps together, a plan that has its time by now only as a mark.
  Of others one sees what is planned (`PlannedDays`). `other_times` explain a gap without a ticket: never charged, never seen by a customer. Gaps of others: `RightJudge`.
- `Hints` (`store/hints.go`) explains gaps by the traces in the history. Only for the own days: never show anybody when others did what.
- `internal/roads` is the only way to the map service: addresses, no names, never where somebody is; customers with `no_map`
  not at all (the terms forbid personal data). Answers are kept in `places` and `drives`, also "not found". Default is `osm`:
  Nominatim and OSRM of FOSSGIS, run by volunteers. Keep to their rules: `pace` (one a second, ten a minute), one question at a
  time (`asking`), a User-Agent with a contact, credits below the map. No request that nobody looks at.
- No device lists, inventories or guides here, by decision of the owner: they belong into the documentation.
- Response times: `respond_by` is set when a ticket is made, `respond` notes the first reaction; business hours are
  `internal/worktime`. `internal/routine` runs what is due by the clock.
- `internal/api`: every route names who may call it. Changing requests need the header `X-PK95: 1`.
  A stored secret is never sent to a server other than the one it was entered for.
- `internal/notify`: a notice is written in the transaction of what it is about, `Deliver` sends it. Without
  `notify_details` no title or customer leaves the house. `internal/backup`: its test restores one, keep it that way.
- `internal/backup/outside.go`: an encrypted copy (format `age`) by SFTP. Nothing leaves unencrypted, and the password goes only to a server
  whose key a person has confirmed (`outside_key`); a changed key stops it. There it removes only files with our names.
- Passkeys: `internal/api/passkeys.go`, as in PK95 Monitoring. `passkey_only` is lifted only by a new password from an
  administrator or `reset-login`.
- `POST /api/alerts` takes the JSON webhook of PK95 Monitoring; the token belongs to one customer.
- There may be hundreds of customers: every `<select>` named `customer` or `customer_id` opens a window to search in (`web/pickcustomer.js`,
  `FindCustomers`). The value stays in the `<select>`, forms need nothing for it.
- `web/`: `html\`…\`` in `core.js` escapes every value; never build HTML another way. `web/ui` is an unchanged copy
  of `~/code/pk95design/ui`. Avoid the package's attribute names (`data-hint`, `data-state` …) for own purposes.
