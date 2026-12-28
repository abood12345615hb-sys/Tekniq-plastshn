package psn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountFromRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, _, ok := r.BasicAuth(); !ok || u != clientID {
			w.WriteHeader(401)
			return
		}
		if r.Method == "POST" {
			if r.FormValue("code") != "abc" {
				w.WriteHeader(400)
				return
			}
			w.Write([]byte(`{"access_token":"tok/1"}`))
			return
		}
		if !strings.HasSuffix(r.URL.EscapedPath(), "/tok%2F1") {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(`{"user_id":"1234567890123456789","online_id":"shop_ps4"}`))
	}))
	defer srv.Close()
	tokenURL = srv.URL
	a, err := FromRedirect(context.Background(), " https://remoteplay.dl.playstation.net/remoteplay/redirect?code=abc&cid=1 ")
	if err != nil || a.ID != "FYHpffQQIhE=" || a.Name != "shop_ps4" {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range []string{"", "abc", "https://evil.example/?code=abc", "https://remoteplay.dl.playstation.net/remoteplay/redirect?error=x"} {
		if _, err := FromRedirect(context.Background(), bad); err != ErrLink {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := FromRedirect(context.Background(), "https://remoteplay.dl.playstation.net/remoteplay/redirect?code=old"); err == nil {
		t.Error("expired code accepted")
	}
}
