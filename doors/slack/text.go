package slack

import (
	"regexp"
	"strings"
)

var (
	mdLink    = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6}\s+(.+)$`)
	mdBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	mdBullet  = regexp.MustCompile(`(?m)^(\s*)[-*] `)
)

// mrkdwn writes Markdown as Claude writes it in Slack's own markup. What is between ``` fences is
// shown as it is: a draft's text, for one, where a link must show where it goes.
func mrkdwn(text string) string {
	parts := strings.Split(strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text), "```")
	for i := 0; i < len(parts); i += 2 {
		t := mdLink.ReplaceAllString(parts[i], "<$2|$1>")
		t = mdHeading.ReplaceAllString(t, "*$1*")
		t = mdBold.ReplaceAllString(t, "*$1*")
		parts[i] = mdBullet.ReplaceAllString(t, "$1• ")
	}
	return strings.Join(parts, "```")
}

var (
	slLabelled = regexp.MustCompile(`<(https?://[^|>]+)\|([^>]+)>`)
	slLink     = regexp.MustCompile(`<(https?://[^>]+)>`)
	slChannel  = regexp.MustCompile(`<#C\w+\|([^>]+)>`)
)

// plain returns the person's message as they typed it: Slack's links and escapes undone.
func plain(text string) string {
	text = slLabelled.ReplaceAllString(text, "$2 ($1)")
	text = slLink.ReplaceAllString(text, "$1")
	text = slChannel.ReplaceAllString(text, "#$1")
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(text)
}

var notThread = regexp.MustCompile(`[^a-z0-9-]+`)

// threadName turns a channel's name into a thread's name.
func threadName(channel string) string {
	n := strings.Trim(notThread.ReplaceAllString(strings.ToLower(channel), "-"), "-")
	if len(n) > 40 {
		n = strings.Trim(n[:40], "-")
	}
	if n == "" {
		return "channel"
	}
	return n
}

// chunks cuts text into parts of at most size bytes, at a line break when it can.
func chunks(text string, size int) []string {
	var out []string
	for len(text) > size {
		cut := strings.LastIndex(text[:size], "\n")
		if cut <= size/2 {
			cut = size
			for cut > 0 && !utf8Start(text[cut]) {
				cut--
			}
		}
		out = append(out, text[:cut])
		text = strings.TrimLeft(text[cut:], "\n")
	}
	if text != "" {
		out = append(out, text)
	}
	// A fenced block cut in two is closed at the end of a part and opened again in the next: its
	// text stays shown as it is.
	open := false
	for i, part := range out {
		if open {
			part = "```\n" + part
		}
		if strings.Count(part, "```")%2 == 1 {
			part += "\n```"
			open = true
		} else {
			open = false
		}
		out[i] = part
	}
	return out
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
