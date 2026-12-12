package browser

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// MaxRefused is how many refused hosts a proxy remembers.
const MaxRefused = 20

// Proxy lets her browser reach only the hosts of a mission: an HTTP proxy on the loopback, for one
// run. It answers CONNECT (https) and plain http, one request per connection; any other host is
// refused before it is even looked up, and remembered (architecture § 3.8).
type Proxy struct {
	allowed []string
	ln      net.Listener
	mu      sync.Mutex
	refused map[string]bool
	wg      sync.WaitGroup
	// Dial reaches an allowed host; net.Dialer when nil (tests replace it).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Ports a proxy lets the browser reach.
var Ports = []string{"80", "443"}

// Start starts a proxy for the hosts: a domain, or *.domain for it and its subdomains.
func Start(hosts []string) (*Proxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	px := &Proxy{ln: ln, refused: map[string]bool{}}
	for _, h := range hosts {
		px.allowed = append(px.allowed, strings.ToLower(strings.TrimSuffix(h, ".")))
	}
	px.wg.Add(1)
	go px.serve()
	return px, nil
}

// URL is where the browser reaches the proxy.
func (px *Proxy) URL() string { return "http://" + px.ln.Addr().String() }

// Close stops the proxy and its connections' new requests.
func (px *Proxy) Close() error {
	err := px.ln.Close()
	px.wg.Wait()
	return err
}

// Refused lists the hosts the proxy refused, sorted.
func (px *Proxy) Refused() []string {
	px.mu.Lock()
	defer px.mu.Unlock()
	out := make([]string, 0, len(px.refused))
	for h := range px.refused {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Allows says whether the proxy lets the browser reach host:port.
func (px *Proxy) Allows(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || !slices.Contains(Ports, port) {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || net.ParseIP(host) != nil {
		return slices.Contains(px.allowed, host) // an address only when named as such
	}
	for _, a := range px.allowed {
		if d, ok := strings.CutPrefix(a, "*."); ok {
			if host == d || strings.HasSuffix(host, "."+d) {
				return true
			}
		} else if host == a {
			return true
		}
	}
	return false
}

func (px *Proxy) refuse(hostport string) {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	px.mu.Lock()
	if len(px.refused) < MaxRefused {
		px.refused[strings.ToLower(host)] = true
	}
	px.mu.Unlock()
}

func (px *Proxy) serve() {
	defer px.wg.Done()
	for {
		c, err := px.ln.Accept()
		if err != nil {
			return
		}
		go px.handle(c)
	}
}

func (px *Proxy) dial(addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if px.Dial != nil {
		return px.Dial(ctx, "tcp", addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

func (px *Proxy) handle(c net.Conn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	if req.Method == http.MethodConnect {
		addr := req.Host
		if !px.Allows(addr) {
			px.refuse(addr)
			io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
			return
		}
		up, err := px.dial(addr)
		if err != nil {
			io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
			return
		}
		defer up.Close()
		io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() {
			if br.Buffered() > 0 {
				b, _ := br.Peek(br.Buffered())
				up.Write(b)
				br.Discard(len(b))
			}
			io.Copy(up, c)
			if tc, ok := up.(interface{ CloseWrite() error }); ok {
				tc.CloseWrite()
			}
		}()
		io.Copy(c, up)
		return
	}
	// Plain http: one request, then the connection closes, so that each request is checked.
	addr := req.URL.Host
	if req.URL.Scheme != "http" || addr == "" {
		io.WriteString(c, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n")
		return
	}
	if req.URL.Port() == "" {
		addr = net.JoinHostPort(req.URL.Hostname(), "80")
	}
	if !px.Allows(addr) {
		px.refuse(addr)
		io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	up, err := px.dial(addr)
	if err != nil {
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer up.Close()
	req.Header.Del("Proxy-Connection")
	req.Header.Del("Proxy-Authorization")
	req.Close = true
	if req.Write(up) != nil {
		return
	}
	io.Copy(c, up)
}
