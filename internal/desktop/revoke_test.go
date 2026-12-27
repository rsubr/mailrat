package desktop

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mailrat/mailrat/internal/accounts"
	"github.com/mailrat/mailrat/internal/storage"
)

func TestRemoveAccountRevoke(t *testing.T) {
	var a *App
	var got []string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.HasAccount("a1") {
			t.Error("token deleted before revocation")
		}
		got = append(got, r.Method+" "+r.PostFormValue("token"))
		w.WriteHeader(status)
	}))
	defer srv.Close()
	old := accounts.RevokeURL
	defer func() { accounts.RevokeURL = old }()
	accounts.RevokeURL = srv.URL

	setup := func() {
		a = appWithStore(t)
		if err := a.store.UpsertAccount(storage.Account{ID: "a1", Email: "a1@x.test", TokenJSON: `{"access_token":"at","refresh_token":"rt"}`}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want bool) {
		t.Helper()
		revoked, err := a.RemoveAccountAndRevoke("a1")
		if err != nil || revoked != want || a.HasAccount("a1") {
			t.Fatal(revoked, err, a.HasAccount("a1"))
		}
	}

	setup()
	if err := a.RemoveAccount("a1"); err != nil || len(got) != 0 {
		t.Fatal("plain removal revoked", err, got)
	}
	setup()
	check(true)
	if len(got) != 1 || got[0] != "POST rt" {
		t.Fatal(got)
	}
	setup()
	status = http.StatusBadRequest // already revoked
	check(false)
	setup()
	srv.Close() // offline
	check(false)
}
