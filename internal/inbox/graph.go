package inbox

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/graph"
	"pk95ticket/internal/store"
)

const maxPerLook = 300 // pages: of a full mailbox the rest comes with the next look

// graphAccount is the mailbox of Microsoft 365 in the settings.
func (w *Worker) graphAccount(set store.Settings, secret string) graph.Account {
	return graph.For(w.Store, set, secret, set.MailBox)
}

func graphKey(set store.Settings) string {
	return strings.ToLower("graph|" + set.Mailbox() + "|" + set.MailFolder)
}

// CheckGraph opens the folder and returns the number of mails in it.
func (w *Worker) CheckGraph(ctx context.Context, set store.Settings, secret string) (int, error) {
	f, err := w.Graph.Find(ctx, w.graphAccount(set, secret), set.MailFolder)
	if err != nil {
		return 0, inWords(err)
	}
	return f.Total, nil
}

// inWords makes an error for people out of one of Microsoft.
func inWords(err error) error {
	if e, ok := errors.AsType[*graph.Error](err); ok {
		return &userError{e.Text, errors.Join(err, e.Unwrap())}
	}
	return err
}

// fetchGraph hands over every mail that has come into the folder since the last look, also one that somebody has moved there.
// The first look only goes through what is there without loading it: old mails do not become tickets.
func (w *Worker) fetchGraph(ctx context.Context, set store.Settings, secret string, cur store.Cursor, save func(raw []byte, received time.Time, cur store.Cursor) error) (store.Cursor, error) {
	a := w.graphAccount(set, secret)
	if key := graphKey(set); cur.Mailbox != key {
		cur = store.Cursor{Mailbox: key, Since: time.Now().Add(-time.Minute).Unix()}
	}
	n, renewed := 0, false
	for range maxPerLook {
		if cur.Link == "" {
			f, err := w.Graph.Find(ctx, a, set.MailFolder)
			if err != nil {
				return cur, inWords(err)
			}
			cur.Link, cur.Done = w.Graph.First(a, f.ID), nil
		}
		mails, next, last, err := w.Graph.Page(ctx, a, cur.Link)
		if errors.Is(err, graph.ErrStale) && !renewed { // those since the last look; what is known does not come twice
			renewed = true
			cur.Link, cur.Done = "", nil
			cur.Since = max(cur.Since, time.Unix(cur.Time, 0).AddDate(0, 0, -1).Unix())
			continue
		}
		if err != nil {
			return cur, inWords(err)
		}
		for _, m := range mails {
			if m.Removed != nil || m.ID == "" || m.Received.Unix() < cur.Since || slices.Contains(cur.Done, m.ID) {
				continue
			}
			if n++; n > maxPerFetch {
				return cur, nil
			}
			raw, size, err := w.Graph.Mail(ctx, a, m.ID, maxMail)
			if err != nil {
				return cur, inWords(err)
			}
			before := cur.Done
			cur.Done = append(slices.Clip(before), m.ID)
			if raw == nil { // deleted in the meantime
				continue
			}
			if size > maxMail {
				raw = headOnly(raw)
			}
			if err := save(raw, m.Received, cur); err != nil {
				cur.Done = before
				return cur, err
			}
		}
		cur.Link, cur.Done = next, nil
		if last {
			cur.Since = 0 // from now on all that comes in is new, however old it is
			return cur, nil
		}
	}
	return cur, nil
}
