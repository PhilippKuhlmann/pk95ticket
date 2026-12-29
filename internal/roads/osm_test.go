package roads

import (
	"context"
	"testing"
	"time"
)

// The rules of the services: never two at once, not more than ten a minute, and nobody waits forever.
func TestPace(t *testing.T) {
	p, now := &pace{}, time.Unix(1_800_000_000, 0)
	var sent []time.Time
	for i := range 40 { // somebody asks twice a second
		if at, ok := p.next(now.Add(time.Duration(i) * 500 * time.Millisecond)); ok {
			sent = append(sent, at)
		}
	}
	for i := range 40 { // and again later
		if at, ok := p.next(now.Add(50*time.Second + time.Duration(i)*2*time.Second)); ok {
			sent = append(sent, at)
		}
	}
	if len(sent) < 20 {
		t.Errorf("too strict: %d", len(sent))
	}
	for i := range sent {
		if i > 0 && sent[i].Sub(sent[i-1]) < time.Second {
			t.Errorf("%d follows after %s", i, sent[i].Sub(sent[i-1]))
		}
		if i >= perMinute && sent[i].Sub(sent[i-perMinute]) < time.Minute {
			t.Errorf("%d: eleven within %s", i, sent[i].Sub(sent[i-perMinute]))
		}
	}
	if _, ok := (&pace{last: []time.Time{now.Add(20 * time.Second)}}).next(now); ok {
		t.Error("nobody waits that long")
	}
}

func TestWhoIsPaced(t *testing.T) {
	for raw, paced := range map[string]bool{Nominatim: true, FOSSGIS: true, "http://127.0.0.1:5000": false, "http://192.168.1.5": false, "http://localhost": false} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // who has to wait gives up at once
		first := keepPace(context.Background(), raw)
		if second := keepPace(ctx, raw); first != nil || (second != nil) != paced {
			t.Errorf("%s: %v, %v", raw, first, second)
		}
	}
}
