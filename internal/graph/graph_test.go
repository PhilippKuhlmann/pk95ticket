package graph

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyATenantIsATenant(t *testing.T) {
	for s, want := range map[string]bool{"11111111-2222-3333-4444-555555555555": true, "firma.onmicrosoft.com": true, "firma.de": true, "common": false, "": false, "../x": false, "a/b.de": false, "firma.de?x=1": false, "firma": false, "firma.de/": false} {
		if Tenant(s, false) != want {
			t.Error(s)
		}
	}
	if !Tenant("consumers", true) || App("x") {
		t.Error("consumers")
	}
}

// A redirect must not take the secret of the app along.
func TestTheSecretFollowsNoRedirect(t *testing.T) {
	thief := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("somebody else was asked") }))
	defer thief.Close()
	there := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, thief.URL, http.StatusTemporaryRedirect)
	}))
	defer there.Close()
	c := New()
	c.Login, c.API = there.URL, there.URL
	if err := c.Check(t.Context(), Account{Tenant: "firma.de", App: "x", Secret: "geheim"}); err == nil || strings.Contains(err.Error(), "geheim") {
		t.Error(err)
	}
}
