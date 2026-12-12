package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"github.com/godbus/dbus/v5"
)

// bubbleFor is how long a bubble stays on the screen. Fyne sends its notifications with an
// expire_timeout of 0, which the freedesktop specification reads as "never": they stayed until
// the person closed each one. The desktop's own list keeps them after they go.
const bubbleFor = 10 * time.Second

var (
	iconOnce sync.Once
	iconPath string
)

// bubbleIcon is the window's icon as a file, for the bubbles; empty when it cannot be written.
func bubbleIcon() string {
	iconOnce.Do(func() {
		dir, err := os.UserCacheDir()
		if err != nil {
			return
		}
		p := filepath.Join(dir, "assistant-desktop", "icon.svg")
		if os.MkdirAll(filepath.Dir(p), 0o700) == nil && os.WriteFile(p, appIcon, 0o600) == nil {
			iconPath = p
		}
	})
	return iconPath
}

// desktopBubble shows a notification through the desktop's notification service, for bubbleFor;
// where that service cannot be reached, it lets Fyne send it.
func desktopBubble(a fyne.App) func(title, body string) {
	return func(title, body string) {
		conn, err := dbus.SessionBus() // shared, never closed
		if err == nil {
			obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
			err = obj.Call("org.freedesktop.Notifications.Notify", 0, a.UniqueID(), uint32(0), bubbleIcon(),
				title, body, []string{}, map[string]dbus.Variant{}, int32(bubbleFor/time.Millisecond)).Err
		}
		if err != nil {
			a.SendNotification(fyne.NewNotification(title, body))
		}
	}
}
