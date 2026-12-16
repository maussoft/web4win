package weburl

import "testing"

func TestParse(t *testing.T) {
	for _, c := range []struct{ in, base, want string }{
		{"http://EXAMPLE.com:80/a/../b?x y#z", "", "http://example.com/b?x%20y#z"},
		{"  /c/./d  ", "https://h/a/b", "https://h/c/d"},
		{"http://0x7f.1/", "", "http://127.0.0.1/"},
		{"http://[0:0::1]/", "", "http://[::1]/"},
		{"https://ÉXAMPLE.de/", "", "https://xn--xample-9ua.de/"},
		{"file:///C|/x", "", "file:///C:/x"},
		{"..", "file:///C:/", "file:///C:/"},
		{"sc:a b ?q", "", "sc:a b%20?q"},
		{"#f", "mailto:x", "mailto:x#f"},
		{"//x/y", "sc://h/p", "sc://x/y"},
		{"web+demo:/.//not-a-host/", "", "web+demo:/.//not-a-host/"},
		{"http://a:b@c/", "", "http://a:b@c/"},
		{"http://h/?'", "", "http://h/?%27"},
		{"x:/?'", "", "x:/?'"},
	} {
		got, ok := ParseRef(c.in, c.base)
		if !ok || got != c.want {
			t.Errorf("ParseRef(%q, %q) = %q, %v, want %q", c.in, c.base, got, ok, c.want)
		}
	}
	for _, in := range []string{"http://a b/", "http://[::1/", "http://1.2.3.256/", "http://:80/", "mailto", "http://exa%41mple%/", "http://\u00e9\u200d.de/"} {
		if _, err := Parse(in, nil); err == nil {
			t.Errorf("Parse(%q) did not fail", in)
		}
	}
}

func TestSet(t *testing.T) {
	for _, c := range []struct{ href, name, value, want string }{
		{"http://h/p", "protocol", "https", "https://h/p"},
		{"http://h/p", "protocol", "foo", "http://h/p"},
		{"http://h:81/p", "host", "x:82", "http://x:82/p"},
		{"http://h:81/p", "hostname", "x:82", "http://h:81/p"},
		{"http://h/p", "port", "8080abc", "http://h:8080/p"},
		{"http://h/p", "port", "", "http://h/p"},
		{"http://h/p", "pathname", "a b/c", "http://h/a%20b/c"},
		{"http://h/p?q", "search", "", "http://h/p"},
		{"http://h/p", "hash", "#x y", "http://h/p#x%20y"},
		{"sc:a  ?q", "search", "", "sc:a %20"},
		{"file:///p", "username", "u", "file:///p"},
	} {
		u, err := Parse(c.href, nil)
		if err != nil {
			t.Fatal(err)
		}
		u.Set(c.name, c.value)
		if got := u.String(); got != c.want {
			t.Errorf("setting %s of %q to %q: %q, want %q", c.name, c.href, c.value, got, c.want)
		}
	}
}

func TestForm(t *testing.T) {
	got := ParseForm("a=b+c&&%C3%A9=%zz&x&%FF")
	want := [][2]string{{"a", "b c"}, {"\u00e9", "%zz"}, {"x", ""}, {"\ufffd", ""}}
	if len(got) != len(want) {
		t.Fatalf("ParseForm: %q", got)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("ParseForm pair %d: %q, want %q", i, got[i], want[i])
		}
	}
	if s := SerializeForm([][2]string{{"a b", "~!*"}, {"\u00e9", "&="}}, nil); s != "a+b=%7E%21*&%C3%A9=%26%3D" {
		t.Errorf("SerializeForm: %q", s)
	}
}
