package browser

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAllows(t *testing.T) {
	px := &Proxy{allowed: []string{"shop.example", "*.bank.example", "192.0.2.7"}}
	for hostport, want := range map[string]bool{
		"shop.example:443":      true,
		"SHOP.EXAMPLE.:443":     true,
		"shop.example:80":       true,
		"shop.example:8080":     false,
		"www.shop.example:443":  false,
		"bank.example:443":      true,
		"a.b.bank.example:443":  true,
		"evilbank.example:443":  false,
		"bank.example.evil:443": false,
		"192.0.2.7:443":         true,
		"192.0.2.8:443":         false,
		"[::1]:443":             false,
		"shop.example":          false,
		"":                      false,
	} {
		if got := px.Allows(hostport); got != want {
			t.Errorf("%q: %v, want %v", hostport, got, want)
		}
	}
}

// start runs a proxy whose allowed hosts reach the test's own listeners.
func start(t *testing.T, hosts []string, to map[string]string) *Proxy {
	t.Helper()
	px, err := Start(hosts)
	if err != nil {
		t.Fatal(err)
	}
	px.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, to[addr])
	}
	t.Cleanup(func() { px.Close() })
	return px
}

func TestConnect(t *testing.T) {
	echo, _ := net.Listen("tcp", "127.0.0.1:0")
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	px := start(t, []string{"shop.example"}, map[string]string{"shop.example:443": echo.Addr().String()})
	tunnel := func(host string) (string, net.Conn) {
		c, err := net.Dial("tcp", strings.TrimPrefix(px.URL(), "http://"))
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "CONNECT "+host+" HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
		r := bufio.NewReader(c)
		line, _ := r.ReadString('\n')
		for {
			l, err := r.ReadString('\n')
			if err != nil || l == "\r\n" {
				break
			}
		}
		return line, c
	}
	line, c := tunnel("shop.example:443")
	if !strings.Contains(line, "200") {
		t.Fatalf("allowed: %q", line)
	}
	io.WriteString(c, "ping")
	buf := make([]byte, 4)
	io.ReadFull(c, buf)
	if string(buf) != "ping" {
		t.Errorf("through the tunnel: %q", buf)
	}
	c.Close()
	if line, c := tunnel("evil.example:443"); !strings.Contains(line, "403") {
		t.Errorf("refused: %q", line)
	} else {
		c.Close()
	}
	if got := px.Refused(); len(got) != 1 || got[0] != "evil.example" {
		t.Errorf("refused hosts: %v", got)
	}
}

func TestPlainHTTP(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "page "+r.URL.Path+" "+r.Host)
	}))
	defer site.Close()
	px := start(t, []string{"*.shop.example"}, map[string]string{"www.shop.example:80": strings.TrimPrefix(site.URL, "http://")})
	proxyURL, _ := http.NewRequest("GET", px.URL(), nil)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL.URL)}}
	res, err := client.Get("http://www.shop.example/a")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "page /a www.shop.example" {
		t.Errorf("allowed: %q", b)
	}
	res, err = client.Get("http://leak.example/?q=secret")
	if err != nil || res.StatusCode != http.StatusForbidden {
		t.Errorf("refused: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	if got := px.Refused(); len(got) != 1 || got[0] != "leak.example" {
		t.Errorf("refused hosts: %v", got)
	}
}

func TestFillAndEntry(t *testing.T) {
	got := Fill([]string{"x", "--dir={profile}", "{proxy}"}, map[string]string{"profile": "/p", "proxy": "http://127.0.0.1:1"})
	if strings.Join(got, " ") != "x --dir=/p http://127.0.0.1:1" {
		t.Errorf("%v", got)
	}
}
