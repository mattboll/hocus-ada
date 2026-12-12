//go:build realclaude

// This test runs the browser config.json names (by default Playwright MCP, through npx) as a
// mission's run would, to check what a fake cannot: that the browser goes through the engine's
// proxy, that a host the proxy refuses fails, and where its downloads land. It needs the network,
// and for the default a browser Playwright installed (`npx playwright install chromium`); it
// costs nothing.
//
//	go test -tags realclaude -run RealBrowser -v ./internal/browser/
//
// ASSISTANT_REAL_BROWSER_CONFIG names a config.json whose browser to check instead: what it gives
// up is not checked (a browser without the proxy reaches a refused host; that is what giving it
// up means), only logged. Its tool that navigates is the first listed whose name holds
// "navigate", taking a "url"; the page is read from a tool whose name holds "snapshot" or
// "get-page", if the navigation does not say it.
package browser

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
)

func TestRealBrowserGoesThroughTheProxy(t *testing.T) {
	c := home.Defaults()
	base := t.TempDir()
	if path := os.Getenv("ASSISTANT_REAL_BROWSER_CONFIG"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(base, "config"), 0o700)
		os.WriteFile(filepath.Join(base, "config", "config.json"), b, 0o600)
		if c, err = home.ReadConfig(filepath.Join(base, "config")); err != nil {
			t.Fatal(err)
		}
	}
	b := c.Browser
	if _, err := exec.LookPath(b.Command[0]); err != nil {
		t.Skipf("%s is not on PATH", b.Command[0])
	}
	var px *Proxy
	proxy := ""
	if !b.Gives(home.WithoutProxy) {
		var err error
		if px, err = Start([]string{"example.com", "httpbin.org"}); err != nil {
			t.Fatal(err)
		}
		defer px.Close()
		proxy = px.URL()
	}
	profile, downloads := "", filepath.Join(base, "downloads")
	if !b.Gives(home.WithoutProfile) {
		profile = filepath.Join(base, "profile")
		os.MkdirAll(profile, 0o700)
	}
	os.MkdirAll(downloads, 0o700)
	started := time.Now()
	command, args, err := Entry(c, profile, downloads, proxy)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cl, err := mcp.Start(ctx, mcp.Server{Name: Server, Command: command, Args: args}, base)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	cl.Timeout = time.Minute
	list, err := cl.ListTools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list {
		names = append(names, tl.Name)
	}
	for _, want := range b.Tools {
		if !slices.Contains(names, want) {
			t.Errorf("the browser has no tool %s: %v", want, names)
		}
	}
	t.Logf("its tools: %v", names)
	navigate, read := pick(b.Tools, "navigate"), pick(b.Tools, "snapshot", "get-page")
	if navigate == "" {
		t.Fatalf("no tool that navigates in %v", b.Tools)
	}
	visit := func(u string) (string, bool, error) {
		text, isErr, err := cl.CallTool(ctx, navigate, map[string]any{"url": u})
		if err == nil && !isErr && read != "" && !strings.Contains(text, "Example Domain") {
			time.Sleep(time.Second)
			page, _, _ := cl.CallTool(ctx, read, map[string]any{})
			text += "\n" + page
		}
		return text, isErr, err
	}
	text, isErr, err := visit("https://example.com/")
	if err != nil || isErr || !strings.Contains(text, "Example Domain") {
		t.Errorf("an allowed host: %v %v\n%s", isErr, err, clip(text))
	}
	text, isErr, err = visit("https://example.org/")
	t.Logf("a host the skill does not name: %v %v\n%s", isErr, err, clip(text))
	if px != nil {
		if err == nil && !isErr && strings.Contains(text, "Example Domain") {
			t.Errorf("a refused host was reached:\n%s", clip(text))
		}
		if !slices.Contains(px.Refused(), "example.org") {
			t.Errorf("refused: %v", px.Refused())
		}
	} else {
		t.Logf("without the proxy: reached = %v (nothing holds the hosts)", err == nil && !isErr && strings.Contains(text, "Example Domain"))
	}
	// A file to download, on an allowed host, sent as an attachment as a customer area sends a
	// statement (a PDF link alone may open in the browser's viewer): where does it land?
	name := "download-check-" + time.Now().Format("20060102-150405") + ".pdf"
	text, isErr, err = cl.CallTool(ctx, navigate, map[string]any{"url": "https://httpbin.org/response-headers?Content-Disposition=attachment%3B%20filename%3D" + name})
	t.Logf("a download: %v %v\n%s", isErr, err, clip(text))
	time.Sleep(5 * time.Second)
	folder := downloads
	if d := b.DownloadsDir(); d != "" {
		folder = d
	}
	var got []string
	filepath.WalkDir(folder, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || (profile != "" && strings.HasPrefix(p, profile)) {
			return nil
		}
		if at, err := Arrived(p); err == nil && at.After(started) {
			got = append(got, strings.TrimPrefix(p, folder))
		}
		return nil
	})
	t.Logf("files that arrived in %s: %v", folder, got)
	if !slices.ContainsFunc(got, func(f string) bool { return strings.HasSuffix(f, name) }) {
		t.Errorf("%s did not arrive in the downloads folder: %v", name, got)
	}
	// Out of the person's own folder again: the file this test downloaded, by its path.
	if b.DownloadsDir() != "" {
		os.Remove(filepath.Join(folder, name))
	}
}

// pick is the first tool whose name holds one of the words.
func pick(tools []string, words ...string) string {
	for _, t := range tools {
		for _, w := range words {
			if strings.Contains(t, w) {
				return t
			}
		}
	}
	return ""
}

func clip(s string) string {
	if len(s) > 1500 {
		return s[:1500] + "…"
	}
	return s
}
