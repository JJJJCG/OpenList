package qktest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OpenListTeam/OpenList/v4/drivers/base"
	"github.com/go-resty/resty/v2"
)

// UpdateStorage reuses the driver after Drop, even if the previous Init failed.
func TestInitReloadsEditedCookie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/config" || r.Method != http.MethodGet {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Cookie") != "__pus=fresh" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":401,"code":50051,"message":"st invalid"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":200,"code":0}`))
	}))
	defer srv.Close()

	old := base.RestyClient
	base.RestyClient = resty.New()
	defer func() { base.RestyClient = old }()

	d := &QkTest{conf: Conf{api: srv.URL}}
	ctx := t.Context()
	d.Addition.Cookie = "__pus=expired"
	if err := d.Init(ctx); err == nil || err.Error() != "st invalid" {
		t.Fatalf("expected expired session, got %v", err)
	}
	if err := d.Drop(ctx); err != nil {
		t.Fatal(err)
	}
	d.lastCookieChanged = true
	d.Addition.Cookie = "  __pus=fresh  "
	if err := d.Init(ctx); err != nil {
		t.Fatalf("edited cookie was not used for /config: %v", err)
	}
	if d.currentCookie() != "__pus=fresh" || d.consumeCookieChanged() {
		t.Fatal("runtime cookie or retry flag belongs to the old session")
	}
}

func TestInitRejectsClearedCookie(t *testing.T) {
	d := &QkTest{cookie: "__pus=previous"}
	d.Addition.Cookie = "  "
	if err := d.Init(t.Context()); err == nil || d.currentCookie() != "" {
		t.Fatal("empty configuration must clear the old cookie and fail initialization")
	}
}
