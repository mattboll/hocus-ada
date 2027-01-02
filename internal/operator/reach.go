package operator

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
	"github.com/mattboll/hocus-ada/internal/undo"
)

// Reach is what of the person's servers and files her run is given: she reads them herself, and
// every call of a server's tool is decided by the engine's hook (docs/architecture.md § 3.2,
// § 3.5).
type Reach struct {
	// Servers are the servers of mcp.json classified of the data family, loaded beside the
	// engine's own. A server of the web family is never in a run that holds the person's data (I1).
	Servers map[string]mcp.Server
	// Connectors says whether a connector of the account is hers and classified of the data
	// family: her run then loads the account's connectors, whose tools the hook decides on.
	Connectors bool
	// Allow are the calls she makes without asking: tools classified read, keep tools with a
	// rule (the hook checks each call against it), exit tools whose destinations the engine can
	// read, through a sender or a rule (the hook lets a call go only to approved destinations,
	// § 3.5), and reading the folders of `files`.
	Allow []string
	// Deny are the tools refused by name: commit, and every tool of a server of the web family or
	// of a connector that is not hers. A tool not classified is refused by the hook.
	Deny []string
	// Folders are the folders she reads (config.json's `files`, settings/access.json), resolved.
	Folders []string
	// Given are those folders, with what they leave out; Refused the folders the engine refused.
	Given   []access.Given
	Refused []access.Refused
	// Desktop says whether the desktop server config.json names is in her run, its allowed tools
	// hers to call at any mark (#25).
	Desktop bool
	// Writes are the folders given for writing (#23): her file tools write them, each change kept
	// to be taken back; Shell are those her shell writes too, small enough for the engine to keep a
	// copy of before each command; TooBig the others, which her shell does not write (#22).
	Writes []string
	Shell  []string
	TooBig []string
}

// ReachOf is the person's servers and files as her run is given them. On an error it returns what
// it could build, never more than the classification allows.
func ReachOf(p home.Paths, c home.Config) (Reach, error) {
	r := Reach{Servers: map[string]mcp.Server{}}
	cl, err := tools.Load(p.Home)
	if err != nil {
		return r, err
	}
	all, err1 := mcp.Servers(p.Home)
	conns, err2 := tools.Connectors(p.Home)
	given, refused, err3 := access.Of(p, c)
	senders, err4 := send.Load(p.Home)
	names := make([]string, 0, len(cl))
	for name := range cl {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		s := cl[name]
		loaded := false
		switch {
		case slices.Contains(engineServers, name):
		case s.Family != tools.Data:
		case tools.IsConnector(name):
			loaded = slices.Contains(conns, name)
			r.Connectors = r.Connectors || loaded
		default:
			if srv, ok := all[name]; ok && err1 == nil {
				r.Servers[name] = srv
				loaded = true
			}
		}
		for _, t := range sortedTools(s) {
			rule := tools.Rule(name, t)
			switch class := s.Tools[t]; {
			case !loaded || class == tools.Commit:
				r.Deny = append(r.Deny, rule)
			case class == tools.Read:
				r.Allow = append(r.Allow, rule)
			case class == tools.Keep && s.Keep[t] != nil:
				r.Allow = append(r.Allow, rule)
			case class == tools.Exit && (s.Keep[t] != nil || sends(senders, name, t)):
				r.Allow = append(r.Allow, rule)
			}
		}
	}
	// The desktop (#25): its allowed tools are hers, at any mark, without a card. The desktop holds
	// what they could send or pay (an application the person marked waits for their answer there),
	// and each call marks her (§ 3.2). Loaded even when its server is not classified; never a
	// server of the web family, nor one of the engine's or a connector.
	if dt := c.Desktop; dt.Set() && !slices.Contains(engineServers, dt.Server) && !tools.IsConnector(dt.Server) {
		if s, had := cl[dt.Server]; !had || s.Family == tools.Data {
			if srv, ok := all[dt.Server]; ok && err1 == nil {
				r.Servers[dt.Server] = srv
				r.Desktop = true
				allow, deny := desk.Rules(c)
				r.Allow = append(r.Allow, allow...)
				r.Deny = append(r.Deny, deny...)
			}
		}
	}
	// Each folder given, a refused one left out alone; what looks like a secret in it, by its name
	// (#108) or its content (#3), denied.
	given, _ = access.Look(given)
	r.Given, r.Refused, r.Folders = given, refused, access.Paths(given)
	for _, g := range given {
		r.Allow = append(r.Allow, "Read(/"+g.Path+"/**)")
		r.Deny = append(r.Deny, g.Denies()...)
		if !g.Write {
			continue
		}
		// Given for writing: written by her file tools and her shell, what looks like a secret
		// denied for writing as for reading.
		r.Writes = append(r.Writes, g.Path)
		r.Allow = append(r.Allow, "Edit(/"+g.Path+"/**)")
		for _, d := range g.Denies() {
			r.Deny = append(r.Deny, "Edit"+strings.TrimPrefix(d, "Read"))
		}
		if undo.Fits(g.Path, g.SecretName) == nil {
			r.Shell = append(r.Shell, g.Path)
		} else {
			r.TooBig = append(r.TooBig, g.Path)
		}
	}
	return r, errors.Join(err1, err2, err3, err4)
}

// sends says whether a sender maps the tool of server.
func sends(ss send.Senders, server, tool string) bool {
	for _, s := range ss {
		if s.Server == server && s.Tool == tool {
			return true
		}
	}
	return false
}

// engineServers are the engine's own servers in her run: a server of hers by one of these names
// is never loaded.
var engineServers = []string{ServerName, "assistant-ask"}

func sortedTools(s tools.Server) []string {
	out := make([]string, 0, len(s.Tools))
	for t := range s.Tools {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// FilesView is what her prompt says of the folders she may read, and of what could not be given.
func FilesView(r Reach, err error) string {
	var b strings.Builder
	if len(r.Folders) > 0 {
		b.WriteString("# The person's files\n\nYou may read, search and list these folders of theirs; " +
			"reading them is reading outside content: " + strings.Join(r.Folders, ", ") + ". " +
			"The files in them that look like secrets (a .env, a private key, a database dump) or hold one (a key or a token pasted in) are left out, " +
			"unless the person gave one back: never ask for their content.\n\n")
		switch {
		case len(r.Writes) == 0:
			b.WriteString("You write in none of them. If the person wants you to work in one (sort, rename, write a file there), propose it " +
				"for writing (kind: access, \"write\": true), once.\n\n")
		default:
			b.WriteString("They gave you these for writing too: " + strings.Join(r.Writes, ", ") + ". There your file tools write, " +
				"and your shell moves, renames, creates and deletes, without asking: the engine keeps what each change replaced, 30 days, " +
				"and undo takes a turn back. Do there what they ask; never delete what you were not asked to. ")
			if len(r.TooBig) > 0 {
				b.WriteString("Your shell does not write " + strings.Join(r.TooBig, ", ") + ", too big for the engine to keep a copy of " +
					"before each command: your file tools still do. ")
			}
			b.WriteString("\n\n")
		}
	}
	for _, x := range r.Refused {
		b.WriteString("The engine does not give you " + x.As + ": " + x.Why + ". Tell the person in one line if it matters to what they ask, " +
			"and offer a folder inside it instead.\n\n")
	}
	if err != nil {
		b.WriteString("Some of the person's servers or files could not be given to you: " +
			strings.Join(strings.Fields(err.Error()), " ") + ". Tell them, in one line, if it matters to what they ask.\n\n")
	}
	return b.String()
}
