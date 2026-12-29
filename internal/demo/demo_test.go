package demo

import (
	"context"
	"testing"

	"pk95ticket/internal/store"
)

func TestSeed(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := Seed(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	c, err := st.Counts(context.Background(), 1)
	if err != nil || c.New != 3 || c.Incoming != 3 || c.Respond != 2 || c.Late != 0 || c.Judge != 1 || c.Ready != 2 || c.Suggested != 2 || c.Asleep != 1 {
		t.Errorf("counts %+v, %v", c, err)
	}
}
