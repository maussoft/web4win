package wpt

import (
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestParsePipes(t *testing.T) {
	got := ParsePipes(`header(Access-Control-Allow-Origin,*)|status(404)|sub|header(X-A,a\,b,True)`)
	want := []Pipe{{"header", []string{"Access-Control-Allow-Origin", "*"}}, {"status", []string{"404"}}, {"sub", nil}, {"header", []string{"X-A", "a,b", "True"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestSub(t *testing.T) {
	s := &Server{Ports: []string{"8000", "8001"}}
	r := httptest.NewRequest("GET", "http://web-platform.test:8000/a/b.sub.html?x=%3Cy%3E", nil)
	in := `{{host}} {{domains[www]}} {{hosts[alt][www1]}} {{hosts[][]}} {{ports[http][1]}} {{ports[https][0]}} {{location[server]}} {{location[path]}} {{GET[x]}} {{$id:host}}/{{$id}} {{unknown}}`
	want := `web-platform.test www.web-platform.test www1.not-web-platform.test web-platform.test 8001 8443 http://web-platform.test:8000 /a/b.sub.html &lt;y&gt; web-platform.test/web-platform.test {{unknown}}`
	if got := string(s.Sub([]byte(in), r)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
