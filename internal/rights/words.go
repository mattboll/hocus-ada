package rights

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/forge"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// words is a proposal in the person's words (#72): every element of what it sets, each marked
// when it differs from what the file held, and nothing else of the file. A skill and the style are
// text: their difference is shown as it is. The raw difference is `assistant rights show <id>`.
func (r *Rights) words(p Proposal) string {
	lang := r.Config.Lang()
	switch p.Kind {
	case Tools:
		return r.toolsWords(p)
	case Resource:
		now, _ := resources.ParseOne(p.Content)
		var was []field
		rs, err := resources.Parse([]byte(p.Before))
		old, had := rs[p.Name]
		if err == nil && had {
			was = resourceFields(lang, old)
		}
		text := fieldsText(lang, resourceFields(lang, now), was, had)
		if now.Rclone != "" {
			text += say.Say(lang, "res_means_rclone") + "\n"
		}
		if now.Read == resources.ReadYou {
			text += say.Say(lang, "res_means_you") + "\n"
		}
		return text
	case Designation:
		now, _ := designate.ParseOne(p.Content)
		var was []field
		ds, err := designate.Parse([]byte(p.Before))
		old, had := ds[p.Name]
		if err == nil && had {
			was = designationFields(lang, old)
		}
		return fieldsText(lang, designationFields(lang, now), was, had)
	case Sender:
		now, _ := send.ParseOne(p.Content)
		var was []field
		ss, err := send.Parse([]byte(p.Before))
		old, had := ss[p.Name]
		if err == nil && had {
			was = senderFields(lang, old)
		}
		return fieldsText(lang, senderFields(lang, now), was, had) + say.Say(lang, "send_means") + "\n"
	case Access:
		return r.accessWords(p)
	case Server:
		return serverWords(lang, p)
	case Desktop:
		return desktopWords(lang, p)
	case Command:
		return commandWords(lang, p)
	case Project:
		now, _ := project.ParseOne(p.Content)
		var was []field
		ps, err := project.Parse([]byte(p.Before))
		old, had := ps[p.Name]
		if err == nil && had {
			was = projectFields(lang, old)
		}
		return fieldsText(lang, projectFields(lang, now), was, had) + projectReach(lang, p.Name, now) + say.Say(lang, "proj_means") + "\n"
	case Destination:
		return say.Say(lang, "dest_means") + "\n"
	case List:
		if p.Item != "" {
			return "" // the headline names it, and the list
		}
		var b strings.Builder
		for _, add := range strings.Split(p.Content, "\n") {
			b.WriteString("- " + add + "\n")
		}
		return b.String()
	}
	return "```diff\n" + Diff(p.Before, r.after(p)) + "```\n"
}

// field is one element of an entry, as the person reads it: id names it to compare it with the
// entry as it was; a field without a label is a whole line.
type field struct {
	id, label, value string
}

func (f field) line(lang string) string {
	if f.label == "" {
		return f.value
	}
	return f.label + say.Say(lang, "words_colon") + f.value
}

// fieldsText writes the fields of an entry, one a line. When the file had the entry (had), a field
// that differs says what it was, and a field it no longer has is said gone.
func fieldsText(lang string, now, was []field, had bool) string {
	old := map[string]field{}
	for _, f := range was {
		old[f.id] = f
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, f := range now {
		seen[f.id] = true
		b.WriteString(f.line(lang))
		if o, ok := old[f.id]; had && !ok {
			b.WriteString(" " + say.Say(lang, "words_was", say.Say(lang, "words_none")))
		} else if had && o.value != f.value {
			b.WriteString(" " + say.Say(lang, "words_was", o.value))
		}
		b.WriteString("\n")
	}
	for _, f := range was {
		switch {
		case seen[f.id]:
		case f.label == "":
			b.WriteString(say.Say(lang, "words_gone_line", f.value) + "\n")
		default:
			b.WriteString(say.Say(lang, "words_gone", f.label, f.value) + "\n")
		}
	}
	return b.String()
}

// compact is a value as JSON on one line: exact, keys sorted.
func compact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// choice says a setting's value in words, or as it is when the engine has no words for it.
func choice(lang, prefix, value string) string {
	key := prefix + value
	if s := say.Say(lang, key); s != "" {
		return s
	}
	return value
}

func resourceFields(lang string, res resources.Resource) []field {
	if res.Rclone != "" {
		fs := []field{
			{"where", say.Say(lang, "res_where"), say.Say(lang, "res_rclone", res.Rclone)},
			{"write", say.Say(lang, "res_deposited"), choice(lang, "res_write_", res.Write)},
		}
		if res.Sort != "" {
			fs = append(fs, field{"sort", say.Say(lang, "res_sort"), res.Sort})
		}
		if res.Unzip {
			fs = append(fs, field{"unzip", say.Say(lang, "res_unzip"), say.Say(lang, "res_unzip_yes")})
		}
		return fs
	}
	fs := []field{
		{"where", say.Say(lang, "res_where"), say.Say(lang, "res_on", res.ID, res.Server)},
		{"read", say.Say(lang, "res_read"), choice(lang, "res_read_", res.Read)},
		{"write", say.Say(lang, "res_write"), choice(lang, "res_write_", res.Write)},
	}
	if res.Tool != "" {
		fs = append(fs, field{"tool", say.Say(lang, "res_tool"), res.Tool})
	}
	if len(res.Use) > 0 {
		fs = append(fs, field{"use", say.Say(lang, "res_use"), strings.Join(res.Use, ", ")})
	}
	return fs
}

func designationFields(lang string, d designate.Designation) []field {
	fs := []field{{"where", say.Say(lang, "des_where"), d.Server + " · " + d.Tool}}
	if len(d.Arguments) > 0 {
		fs = append(fs, field{"args", say.Say(lang, "des_args"), compact(d.Arguments)})
	}
	th := d.Thread
	if th == "" {
		th = say.Say(lang, "general")
	}
	fs = append(fs,
		field{"every", say.Say(lang, "des_every"), say.Say(lang, "des_every_n", d.Every)},
		field{"thread", say.Say(lang, "des_thread"), th},
		field{"items", say.Say(lang, "des_items"), d.Items},
		field{"id", say.Say(lang, "des_id"), d.ID})
	if d.Attachments != "" {
		fs = append(fs, field{"attachments", say.Say(lang, "des_attachments"), d.Attachments})
	}
	return fs
}

func senderFields(lang string, s send.Sender) []field {
	fs := []field{{"through", say.Say(lang, "send_through"), s.Server + " · " + s.Tool}}
	for _, part := range send.Parts {
		if arg := s.Fields[part]; arg != "" {
			fs = append(fs, field{"part " + part, "", say.Say(lang, "send_part", say.Say(lang, "send_part_"+part), arg)})
		}
	}
	addresses := s.Addresses
	if addresses == "" {
		addresses = send.AddressList
	}
	fs = append(fs, field{"addresses", say.Say(lang, "send_addresses"), choice(lang, "send_addresses_", addresses)})
	if s.FilesAs != "" || s.Maps(send.Files) {
		as := s.FilesAs
		if as == "" {
			as = send.FilesPath
		}
		fs = append(fs, field{"files", say.Say(lang, "send_files"), choice(lang, "send_files_", as)})
	}
	if len(s.Arguments) > 0 {
		fs = append(fs, field{"constants", say.Say(lang, "send_constants"), compact(s.Arguments)})
	}
	return fs
}

func projectFields(lang string, pr project.Project) []field {
	var allow []string
	for _, a := range pr.Allow.Outgoing() {
		allow = append(allow, say.Say(lang, "proj_allow_"+a))
	}
	if len(allow) == 0 {
		allow = []string{say.Say(lang, "proj_allow_nothing")}
	}
	list := func(xs []string) string {
		if len(xs) == 0 {
			return say.Say(lang, "words_none")
		}
		return strings.Join(xs, ", ")
	}
	fs := []field{{"path", say.Say(lang, "proj_path"), pr.Path}}
	if !pr.Group() {
		fs = append(fs, field{"branch", say.Say(lang, "proj_branch"), pr.Branch})
	} else {
		// Each repository, its default branch and its forge, as the engine read them.
		var rows []string
		for _, u := range pr.Units() {
			where := "?"
			if r, err := remoteOf(u.Dir); err == nil {
				where = r.Host
			}
			rows = append(rows, fmt.Sprintf("%-16s %-10s %s", u.Name, u.Branch, where))
		}
		fs = append(fs, field{"repos", say.Say(lang, "proj_repos"), "\n" + strings.Join(rows, "\n")},
			field{"sees", "", say.Say(lang, "proj_repos_sees", len(rows))})
	}
	fs = append(fs, field{"allow", say.Say(lang, "proj_allow"), strings.Join(allow, ", ")})
	for _, u := range pr.Units() {
		if r := pr.Repos[u.Name]; r.Allow != nil {
			what := []string{}
			for _, a := range r.Allow.Outgoing() {
				what = append(what, say.Say(lang, "proj_allow_"+a))
			}
			text := say.Say(lang, "proj_except_nothing")
			if len(what) > 0 {
				text = strings.Join(what, ", ")
			}
			fs = append(fs, field{"except_" + u.Name, say.Say(lang, "proj_except", u.Name), text})
		}
	}
	fs = append(fs, []field{
		{"domains", say.Say(lang, "proj_domains"), list(pr.Domains)},
		{"commands", say.Say(lang, "proj_commands"), list(pr.Commands)},
		{"limits", say.Say(lang, "proj_limits"), say.Say(lang, "proj_limits_n", pr.MaxTurns, pr.Minutes, pr.Budget)},
	}...)
	// Each standing instruction, whole, as the agent gets it, in a block shown as it is: free text
	// that nothing in it can make pass for a field of the card (#103).
	for _, ev := range project.Events {
		if text := strings.TrimSpace(pr.On[ev]); text != "" {
			text = strings.ReplaceAll(text, "```", "`\u200b``")
			fs = append(fs, field{"on_" + ev, say.Say(lang, "proj_on_"+ev), "\n```\n" + text + "\n```"})
		}
	}
	return fs
}

// toolsWords is a server's classification in words: what it reaches, then its tools by class,
// each with its rule, each marked when it is new or its class or rule changed, and the tools it
// no longer has.
func (r *Rights) toolsWords(p Proposal) string {
	lang := r.Config.Lang()
	s, _ := tools.ParseServer(p.Content)
	var was tools.Server
	had := false
	if c, err := tools.Parse([]byte(p.Before)); err == nil {
		was, had = c[p.Name]
	}
	var b strings.Builder
	b.WriteString(say.Say(lang, "tools_reaches") + say.Say(lang, "words_colon") + say.Say(lang, "tools_family_"+string(s.Family)))
	if had && was.Family != s.Family {
		b.WriteString(" " + say.Say(lang, "words_was", say.Say(lang, "tools_family_"+string(was.Family))))
	}
	b.WriteString("\n")
	rules := false
	for _, cl := range tools.Classes {
		var names []string
		for name, c := range s.Tools {
			if c == cl {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			continue
		}
		sort.Strings(names)
		var shown []string
		for _, name := range names {
			var notes []string
			rule := ruleWords(lang, s, name)
			if rule != "" {
				notes, rules = append(notes, rule), true
			}
			if had {
				switch old, ok := was.Tools[name]; {
				case !ok:
					notes = append(notes, say.Say(lang, "words_new_bare"))
				case old != cl:
					notes = append(notes, say.Say(lang, "words_was_bare", say.Say(lang, "class_"+string(old))))
				case old == cl && ruleWords(lang, was, name) != rule:
					before := ruleWords(lang, was, name)
					if before == "" {
						before = say.Say(lang, "words_none")
					}
					notes = append(notes, say.Say(lang, "words_was_bare", before))
				}
			}
			if len(notes) > 0 {
				name += " (" + strings.Join(notes, "; ") + ")"
			}
			shown = append(shown, name)
		}
		fmt.Fprintf(&b, "\n%s\n  %s\n", say.Say(lang, "tools_class_"+string(cl)), strings.Join(shown, ", "))
	}
	var gone []string
	for name := range was.Tools {
		if _, ok := s.Tools[name]; !ok {
			gone = append(gone, name)
		}
	}
	if len(gone) > 0 {
		sort.Strings(gone)
		b.WriteString("\n" + say.Say(lang, "tools_gone", strings.Join(gone, ", ")) + "\n")
	}
	if rules {
		b.WriteString("\n" + say.Say(lang, "tools_rule_legend") + "\n")
	}
	return b.String()
}

// ruleWords is a tool's rule in words: a keep tool's, or that it has none; an exit tool's when it
// has one; nothing for the other classes.
func ruleWords(lang string, s tools.Server, name string) string {
	rule, ok := s.Keep[name]
	switch {
	case ok && len(rule) > 0:
		return say.Say(lang, "tools_rule", rule.String())
	case s.Tools[name] == tools.Keep:
		return say.Say(lang, "tools_no_rule")
	}
	return ""
}

// silent is the engine's note on the tools its proposal classes exit for want of a word from the
// server: all of them, or those named.
func silent(lang string, now []tools.Tool, s tools.Server) string {
	var quiet []string
	for _, t := range now {
		if t.Silent && s.Tools[t.Name] == tools.Exit {
			quiet = append(quiet, t.Name)
		}
	}
	switch {
	case len(quiet) == 0:
		return ""
	case len(quiet) == len(now):
		return say.Say(lang, "tools_silent_all")
	}
	slices.Sort(quiet)
	return say.Say(lang, "tools_silent_some", strings.Join(quiet, ", "))
}

// accessWords is a folder she would read, as the person decides on it (#108): where it is, what it
// holds, what she may do there, the files left out because they look like secrets or hold one,
// those given back, and from when.
func (r *Rights) accessWords(p Proposal) string {
	lang := r.Config.Lang()
	f, _ := access.ParseOne(p.Content)
	real, err := r.Paths.Folder(p.Name)
	if err != nil {
		return say.Say(lang, "acc_gone", p.Name) + "\n"
	}
	sum := access.Scan(real)
	holds := say.Say(lang, "acc_holds_n", sum.Files, size(sum.Bytes))
	switch {
	case sum.Repos == 1:
		holds += say.Say(lang, "acc_repo_one")
	case sum.Repos > 1:
		holds += say.Say(lang, "acc_repos_n", sum.Repos)
	default:
		holds += say.Say(lang, "acc_repo_none")
	}
	if sum.More {
		holds += say.Say(lang, "acc_more")
	}
	out := leftLines(lang, sum, f.Include)
	may := say.Say(lang, "acc_may_read")
	if f.Write {
		may = say.Say(lang, "acc_may_write")
	}
	fs := []field{
		{"folder", say.Say(lang, "acc_folder"), p.Name},
		{"holds", say.Say(lang, "acc_holds"), holds},
		{"may", say.Say(lang, "acc_may"), may},
	}
	if len(out) > 0 {
		label := say.Say(lang, "acc_left", len(out))
		if len(out) == 1 {
			label = say.Say(lang, "acc_left_one")
		}
		fs = append(fs, field{"left", label, "\n" + strings.Join(out, "\n")})
	}
	if len(f.Include) > 0 {
		fs = append(fs, field{"given", say.Say(lang, "acc_given"), "\n" + strings.Join(f.Include, "\n")})
	}
	fs = append(fs, field{"from", say.Say(lang, "acc_from"), say.Say(lang, "acc_from_next")})
	text := fieldsText(lang, fs, nil, false) + contentsNote(lang, sum)
	if len(out) > 0 {
		text += say.Say(lang, "acc_give_back") + "\n"
	}
	return text
}

// leftLines are the files of a folder left out, those found by their content said so (#3).
func leftLines(lang string, sum access.Summary, include []string) []string {
	byName, byContent := sum.Left(include)
	out := slices.Clone(byName)
	for _, f := range byContent {
		out = append(out, f+say.Say(lang, "acc_by_content"))
	}
	return out
}

// contentsNote says when the contents of a folder were not read, or not all of them (#3).
func contentsNote(lang string, sum access.Summary) string {
	switch {
	case sum.Missing:
		return say.Say(lang, "acc_unchecked") + "\n"
	case sum.Stopped:
		return say.Say(lang, "acc_stopped", int(access.ContentDeadline.Seconds())) + "\n"
	}
	return ""
}

// size is a number of bytes as a person reads it.
func size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// projectReach is what a project gives beyond its policy (#108): she reads its folder too, the
// files that look like secrets or hold one are left out of her reach and its agents', and the
// tokens to save.
func projectReach(lang, name string, pr project.Project) string {
	fs := []field{{"reads", say.Say(lang, "proj_reads"), say.Say(lang, "proj_reads_yes")}}
	note := ""
	if real, err := filepath.EvalSymlinks(pr.Path); err == nil {
		s := access.Scan(real)
		if left := leftLines(lang, s, nil); len(left) > 0 {
			fs = append(fs, field{"left", say.Say(lang, "proj_left"), "\n" + strings.Join(left, "\n")})
		}
		note = contentsNote(lang, s)
	}
	hosts := pr.Forges(remoteOf)
	token := say.Say(lang, "proj_token_one", name)
	if len(hosts) > 1 {
		var lines string
		for _, h := range slices.Sorted(maps.Keys(hosts)) {
			lines += "\nassistant project token " + name + " --host " + h
		}
		token = say.Say(lang, "proj_token_hosts", lines)
	}
	fs = append(fs, field{"token", say.Say(lang, "proj_token"), token})
	return fieldsText(lang, fs, nil, false) + note
}

// remoteOf reads a repository's origin.
func remoteOf(dir string) (forge.Remote, error) { return forge.RemoteOf(context.Background(), dir) }
