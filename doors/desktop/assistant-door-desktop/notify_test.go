package main

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"github.com/godbus/dbus/v5"
)

// notifications is a desktop's notification service, on the test's own bus: it keeps what it is
// sent.
type notifications struct{ got chan []any }

func (n *notifications) Notify(app string, id uint32, icon, title, body string, actions []string,
	hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	n.got <- []any{app, icon, title, body, timeout}
	return 1, nil
}

// TestABubbleGoesAway: a bubble is sent with an end, not Fyne's "never".
func TestABubbleGoesAway(t *testing.T) {
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	daemon := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, _ := daemon.StdoutPipe()
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	defer daemon.Process.Kill()
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr = strings.TrimSpace(addr)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)

	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	n := &notifications{got: make(chan []any, 1)}
	conn.Export(n, "/org/freedesktop/Notifications", "org.freedesktop.Notifications")
	if r, err := conn.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(r, err)
	}

	desktopBubble(test.NewApp())("A word from her", "Assistant · General")
	select {
	case got := <-n.got:
		if got[2] != "A word from her" || got[3] != "Assistant · General" {
			t.Errorf("the bubble: %v", got)
		}
		if got[4] != int32(10000) {
			t.Errorf("the bubble stays for %v ms, not 10000", got[4])
		}
		if !strings.HasSuffix(got[1].(string), "icon.svg") {
			t.Errorf("the bubble has no icon: %q", got[1])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no bubble reached the desktop")
	}
}
