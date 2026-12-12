package exit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// MaxCard is how many characters of arguments a card shows, whole: what a phone shows without
// end (#72). A bigger call is refused: she splits it, or passes a file.
const MaxCard = 4000

// card is a call's arguments as the person reads them on its card (#72): one block, shown as it
// is by every door (no link, no markup rendered), each argument on its own line, labelled at the
// line's start, a value of several lines indented, so that nothing in a value can pass for a label.
// A message's parts come first and in their order when a sender maps the tool, then the other
// arguments; a value's characters that cannot be seen are shown as ⟨U+…⟩. What the engine says of
// the values (a resource of the person's, characters shown escaped) is in notes, outside the block.
func (x *Exits) card(server, tool string, args json.RawMessage) (block string, notes []string, err error) {
	lang := x.Config.Lang()
	var m map[string]any
	if len(bytes.TrimSpace(args)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(args))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil {
			return "", nil, fmt.Errorf("the engine could not read the call's arguments")
		}
	}
	if len(m) == 0 {
		return "(" + say.Say(lang, "card_no_argument") + ")", nil, nil
	}
	labels := map[string]string{}
	var first []string
	if ss, err := send.Load(x.Paths.Home); err == nil {
		for _, s := range ss {
			if s.Server != server || s.Tool != tool {
				continue
			}
			for _, part := range send.Parts {
				if arg := s.Fields[part]; arg != "" {
					if _, ok := m[arg]; ok && labels[arg] == "" {
						labels[arg] = say.Say(lang, "card_part_"+part)
						first = append(first, arg)
					}
				}
			}
			break
		}
	}
	if c, err := tools.Load(x.Paths.Home); err == nil {
		// An argument that holds a resource comes first: it is where the call goes (§ 3.5).
		for arg, k := range c[server].Keep[tool] {
			if _, ok := m[arg]; ok && k == tools.Resource && !slices.Contains(first, arg) {
				first = append(first, arg)
			}
		}
	}
	var rest []string
	for k := range m {
		if !slices.Contains(first, k) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	keys := append(first, rest...)
	width := 0
	for _, k := range keys {
		if labels[k] == "" {
			labels[k] = k
		}
		width = max(width, len([]rune(labels[k]))+1)
	}
	width = min(width, 14)
	var b strings.Builder
	escaped := false
	ids := map[string]bool{}
	for i, k := range keys {
		if i > 0 {
			b.WriteString("\n")
		}
		v, multi := value(m[k])
		if s, ok := m[k].(string); ok {
			ids[s] = true
		}
		v, e := visible(v)
		escaped = escaped || e
		label := labels[k] + ":"
		if multi {
			b.WriteString(label + "\n" + indent(v))
			continue
		}
		b.WriteString(label + strings.Repeat(" ", max(1, width+1-len([]rune(label)))) + v)
	}
	block = b.String()
	if n := len([]rune(block)); n > MaxCard {
		return "", nil, fmt.Errorf("this call's arguments are too long to show the person on a card (%d characters, at most %d): "+
			"split it, or put the long part in a file of your folder and pass its path", n, MaxCard)
	}
	if rs, err := resources.Load(x.Paths.Home); err == nil {
		for _, name := range rs.Names() {
			if r := rs[name]; r.Server == server && ids[r.ID] {
				id, _ := visible(r.ID)
				notes = append(notes, say.Say(lang, "card_resource", id, name))
			}
		}
	}
	if escaped {
		notes = append(notes, say.Say(lang, "card_invisible"))
	}
	return block, notes, nil
}

// value is an argument's value as it is shown, and whether it takes several lines: a text as it
// is, a list of short texts on one line, anything else as JSON, never escaped for HTML.
func value(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, strings.Contains(t, "\n")
	case []any:
		var parts []string
		for _, e := range t {
			s, ok := e.(string)
			if !ok || s == "" || strings.ContainsAny(s, ",\n") {
				parts = nil
				break
			}
			parts = append(parts, s)
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", "), false
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
	s := strings.TrimSuffix(b.String(), "\n")
	return s, strings.Contains(s, "\n")
}

// visible shows the characters a person cannot see, or that would turn the text around or end the
// block, as ⟨U+…⟩: format characters (zero widths, direction marks and overrides), controls but
// the line break and the tab, and "```". It says whether it shows one.
func visible(s string) (string, bool) {
	var b strings.Builder
	escaped := false
	for i, r := range s {
		hidden := unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && r != '\n' && r != '\t') ||
			r == ' ' || r == ' ' || r == 'ᅟ' || r == 'ᅠ' || r == 'ㅤ' || r == 'ﾠ'
		if r == '`' && strings.HasPrefix(s[i:], "```") {
			hidden = true
		}
		if hidden {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
			escaped = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String(), escaped
}

// indent sets a value of several lines apart from the labels: each line not empty starts with two
// spaces.
func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "\n")
}

// fenced is a block shown as it is by every door.
func fenced(s string) string { return "```\n" + s + "\n```" }

// newNote says which destinations of the call were never approved.
func newNote(lang string, unapproved []destination.One) string {
	names, _ := visible(destination.Names(unapproved))
	return say.Say(lang, "exit_new", names)
}

// serverName is a server as the person knows it: a connector by its name in connectors.json
// ("Google Sheets"), any other by its name in mcp.json.
func serverName(home, server string) string {
	if !tools.IsConnector(server) {
		return server
	}
	if names, err := tools.ConnectorNames(home); err == nil {
		if n, ok := names[server]; ok {
			return n
		}
	}
	return strings.ReplaceAll(strings.TrimPrefix(server, tools.ConnectorPrefix), "_", " ")
}
