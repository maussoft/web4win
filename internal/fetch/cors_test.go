package fetch

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// corsServers starts a server on two ports and a client that maps a.test
// and b.test to it: http://a.test:port is the origin of the page, and
// http://b.test:port another one.
func corsServers(t *testing.T, h http.HandlerFunc) (*Client, string, string) {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	c := New()
	c.MapHosts(map[string]string{"a.test": "127.0.0.1", "b.test": "127.0.0.1"})
	return c, "http://a.test:" + port, "http://b.test:" + port
}

func TestFetchCORS(t *testing.T) {
	var seen []string // the methods and Origin headers that came in
	c, a, b := corsServers(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.Header.Get("Origin"))
		q := r.URL.Query()
		if v := q.Get("acao"); v != "" {
			w.Header().Set("Access-Control-Allow-Origin", v)
		}
		if q.Has("acac") {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if v := q.Get("acam"); v != "" {
			w.Header().Set("Access-Control-Allow-Methods", v)
		}
		if v := q.Get("redirect"); v != "" {
			http.Redirect(w, r, v, http.StatusFound)
			return
		}
		w.Header().Set("X-Secret", "1")
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "body")
	})
	ctx := context.Background()
	get := func(u, mode, creds, method string) (*Response, error) {
		seen = nil
		r, err := c.Fetch(ctx, Request{URL: u, Method: method, Origin: Origin(a + "/"), Mode: mode, Credentials: creds})
		if err == nil {
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			r.Params = map[string]string{"body": string(b)}
		}
		return r, err
	}
	r, err := get(a+"/x", ModeCORS, "", "")
	if err != nil || r.Type != TypeBasic || r.Header.Get("X-Secret") != "1" || seen[0] != "GET " {
		t.Errorf("same origin: %v %+v %v", err, r, seen)
	}
	if _, err := get(b+"/x", ModeCORS, "", ""); !IsCORSError(err) {
		t.Errorf("cross origin without Access-Control-Allow-Origin: %v", err)
	}
	r, err = get(b+"/x?acao=*", ModeCORS, "", "")
	if err != nil || r.Type != TypeCORS || r.Header.Get("X-Secret") != "" || r.ContentType != "text/plain" || r.Params["body"] != "body" || seen[0] != "GET "+a {
		t.Errorf("cross origin with *: %v %+v %v", err, r, seen)
	}
	if _, err := get(b+"/x?acao=*", ModeCORS, CredentialsInclude, ""); !IsCORSError(err) {
		t.Errorf("credentials with *: %v", err)
	}
	if _, err := get(b+"/x?acac&acao="+a, ModeCORS, CredentialsInclude, ""); err != nil {
		t.Errorf("credentials allowed: %v", err)
	}
	r, err = get(b+"/x", ModeNoCORS, "", "")
	if err != nil || r.Type != TypeOpaque || r.Status != 0 || r.InternalStatus != 200 || len(r.Header) != 0 {
		t.Errorf("no-cors: %v %+v", err, r)
	}
	if _, err := get(b+"/x?acao=*", ModeSameOrigin, "", ""); !IsCORSError(err) {
		t.Errorf("same-origin mode: %v", err)
	}
	if _, err := get(b+"/x?acao=*", ModeCORS, "", "PUT"); !IsCORSError(err) || len(seen) != 1 || seen[0] != "OPTIONS "+a {
		t.Errorf("preflight without Allow-Methods: %v %v", err, seen)
	}
	if _, err := get(b+"/x?acao=*&acam=PUT", ModeCORS, "", "PUT"); err != nil || strings.Join(seen, ",") != "OPTIONS "+a+",PUT "+a {
		t.Errorf("preflight: %v %v", err, seen)
	}
	// From a to b to c: the origin of the last request is null.
	_, err = get(b+"/x?acao=*&redirect="+strings.ReplaceAll(b, ":", "%3A")+"/y%3Facao%3D*", ModeCORS, "", "")
	if err != nil || len(seen) != 2 || seen[1] != "GET "+a {
		t.Errorf("redirect within b: %v %v", err, seen)
	}
	_, err = get(b+"/x?acao=*&redirect="+strings.ReplaceAll(a, ":", "%3A")+"/y%3Facao%3D*", ModeCORS, "", "")
	if err != nil || len(seen) != 2 || seen[1] != "GET null" {
		t.Errorf("redirect back to a: %v %v", err, seen)
	}
}
