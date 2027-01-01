// Package rights writes her rules on the person's click: she proposes a skill, a list item or a
// style, the engine proposes what a server's tools do; the person sees the exact difference through a door and clicks; the engine writes the
// file and commits it. Without an answer, nothing changes, ever (I7, I10; docs/architecture.md
// § 6.6).
package rights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/browser"
	"github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/rclone"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/send"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Kind is what a proposal changes.
type Kind string

const (
	Skill       Kind = "skill"       // memory/skills/<name>.md, created or replaced
	List        Kind = "list"        // memory/lists/<name>.md, an item added
	Style       Kind = "style"       // memory/style.md, replaced
	Tools       Kind = "tools"       // settings/tools.json, one server's tools classified
	Resource    Kind = "resource"    // settings/resources.json, one resource's settings
	Designation Kind = "designation" // settings/designations.json, one designation
	Sender      Kind = "sender"      // settings/senders.json, one sender
	Project     Kind = "project"     // settings/projects.json, one project and its policy
	Destination Kind = "destination" // settings/destinations.json, one approved destination
	Access      Kind = "access"      // settings/access.json, one folder she reads (#108)
	Server      Kind = "server"      // mcp.json, one server (#19)
	Desktop     Kind = "desktop"     // config.json, the desktop section (#19)
	Command     Kind = "command"     // settings/commands.json, one of the person's commands (#24)
)

// State is where a proposal stands, as the operator learns it: closed, nothing free.
type State string

const (
	Waiting  State = "waiting"
	Accepted State = "accepted"
	Refused  State = "refused"
	Outdated State = "outdated" // the file changed after it was shown: shown again if still wanted

	deciding State = "deciding" // a click is being applied
)

// From says who proposed: the operator, a reader (whose proposals she never sees, I7), or the
// engine itself, on the person's command.
const (
	FromOperator = "operator"
	FromReader   = "reader"
	FromEngine   = "engine"
)

// Proposal is a change to her rules, kept in the engine's state until the person decides.
type Proposal struct {
	ID      string    `json:"id"` // the id of the post that shows it
	Kind    Kind      `json:"kind"`
	Name    string    `json:"name,omitempty"`
	Content string    `json:"content,omitempty"`
	Item    string    `json:"item,omitempty"`
	Why     string    `json:"why,omitempty"`
	Thread  string    `json:"thread"`
	From    string    `json:"from"`
	Before  string    `json:"before"` // the file as it was shown
	State   State     `json:"state"`
	Created time.Time `json:"created"`
	Decided time.Time `json:"decided,omitzero"`
	Told    bool      `json:"told,omitempty"` // the operator learnt the outcome
	Note    string    `json:"note,omitempty"` // what the engine found when it tried it, counts only
}

// Limits of what a proposal holds.
const (
	MaxContent = 8000
	MaxItem    = 80
	MaxWhy     = 300
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Rights keeps the proposals of one folder.
type Rights struct {
	Paths  home.Paths
	Config home.Config
	Post   func(door.Command) // to the person, through their door
	Yours  journal.Yours
	// Lock takes the folder's exchange lock: her folder has one writer at a time.
	Lock func() (func(), error)
	Now  func() time.Time
	// List returns a server's tools now; a tools.Lister of her folder when nil.
	List func(ctx context.Context, server string) ([]tools.Tool, error)
	// Find tries a designation; designate.Find when nil.
	Find func(ctx context.Context, home string, d designate.Designation) ([]designate.Item, int, error)
}

// New returns the rights of the folder p.
func New(p home.Paths, c home.Config, post func(door.Command)) *Rights {
	return &Rights{Paths: p, Config: c, Post: post, Yours: journal.OpenYours(p)}
}

func (r *Rights) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Rights) list(server string) ([]tools.Tool, error) {
	if r.List != nil {
		return r.List(context.Background(), server)
	}
	return tools.Lister{Home: r.Paths.Home, State: r.Paths.State}.List(context.Background(), server)
}

// File is the path of the file the proposal changes.
func (r *Rights) File(p Proposal) string {
	switch p.Kind {
	case Tools:
		return filepath.Join(r.Paths.Home, tools.File)
	case Resource:
		return filepath.Join(r.Paths.Home, resources.File)
	case Designation:
		return filepath.Join(r.Paths.Home, designate.File)
	case Sender:
		return filepath.Join(r.Paths.Home, send.File)
	case Project:
		return filepath.Join(r.Paths.Home, project.File)
	case Destination:
		return filepath.Join(r.Paths.Home, destination.File)
	case Access:
		return filepath.Join(r.Paths.Home, access.File)
	case Server:
		return filepath.Join(r.Paths.Home, mcpFile)
	case Desktop:
		return filepath.Join(r.Paths.Home, configFile)
	case Command:
		return filepath.Join(r.Paths.Home, command.File)
	case Skill:
		return reader.SkillPath(r.Paths.Home, p.Name)
	case List:
		return form.Lists{Home: r.Paths.Home}.Path(p.Name)
	}
	return filepath.Join(r.Paths.Home, reader.StyleFile)
}

// check refuses a proposal before it is shown.
func (r *Rights) check(p *Proposal) error {
	p.Why = strings.TrimSpace(p.Why)
	if len(p.Why) > MaxWhy || strings.ContainsAny(p.Why, "\n\r") {
		return fmt.Errorf("why: one line, at most %d characters", MaxWhy)
	}
	switch p.Kind {
	case Skill:
		if !nameRE.MatchString(p.Name) {
			return errors.New("a skill's name is lower case letters, digits and -, at most 40")
		}
		p.Content = strings.TrimSpace(p.Content) + "\n"
		if len(p.Content) > MaxContent {
			return fmt.Errorf("a skill is at most %d characters", MaxContent)
		}
		sk, err := reader.ParseSkill(p.Name, p.Content)
		if err != nil {
			return fmt.Errorf("the skill does not parse: %w", err)
		}
		if err := reader.ResolveServers(r.Paths.Home, &sk); err != nil {
			return err
		}
		if sk.Reads.Family == reader.Files {
			return errors.New("a skill reads only the open web now: the person's data you read yourself")
		}
		if sk.Sends != "" {
			return reader.ErrDrafts
		}
		if err := reader.CheckDeposits(r.Paths.Home, sk); err != nil {
			return err
		}
	case List:
		if !nameRE.MatchString(p.Name) {
			return errors.New("a list's name is lower case letters, digits and -, at most 40")
		}
		// One item; the engine alone proposes several at once, one per line of the content.
		adds := []string{p.Item}
		if p.From == FromEngine && strings.TrimSpace(p.Content) != "" {
			adds, p.Item = strings.Split(strings.TrimSpace(p.Content), "\n"), ""
		}
		items, err := form.Lists{Home: r.Paths.Home}.Items(p.Name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for i, add := range adds {
			add = strings.TrimSpace(add)
			if add == "" || len(add) > MaxItem || strings.IndexFunc(add, unicode.IsControl) >= 0 || strings.HasPrefix(add, "-") {
				return fmt.Errorf("a list item is one short line, at most %d characters", MaxItem)
			}
			if slices.Contains(items, add) || slices.Contains(adds[:i], add) {
				return fmt.Errorf("%q is already in %s", add, p.Name)
			}
			adds[i] = add
		}
		if p.Item != "" {
			p.Item, p.Content = adds[0], ""
		} else {
			p.Content = strings.Join(adds, "\n")
		}
	case Style:
		p.Name = ""
		p.Content = strings.TrimSpace(p.Content) + "\n"
		if len(p.Content) > MaxContent {
			return fmt.Errorf("the style is at most %d characters", MaxContent)
		}
	case Tools:
		// The tools are those the server has now: the engine's proposal when no content is
		// given, else a correction that names exactly them.
		if !tools.ValidServer(p.Name) {
			return fmt.Errorf("%q is not a server's name", p.Name)
		}
		now, err := r.list(p.Name)
		if err != nil {
			return err
		}
		if len(now) == 0 {
			return fmt.Errorf("the server %s has no tools", p.Name)
		}
		s := tools.Propose(now)
		if strings.TrimSpace(p.Content) == "" {
			p.Note = silent(r.Config.Lang(), now, s)
		} else {
			if s, err = tools.ParseServer(p.Content); err != nil {
				return err
			}
			if err := s.Matches(now); err != nil {
				return fmt.Errorf("the server %s: %w", p.Name, err)
			}
		}
		p.Content = s.Text()
		if _, err := tools.Load(r.Paths.Home); err != nil {
			return err
		}
	case Resource:
		if !resources.ValidName(p.Name) {
			return errors.New("a resource's name is lower case letters, digits and -, at most 40")
		}
		res, err := resources.ParseOne(p.Content)
		if err != nil {
			return err
		}
		if err := res.CheckNew(); err != nil {
			return err
		}
		if res.Rclone != "" {
			// A folder of the drive: its remote must be one of the person's rclone's (#64).
			t, _ := rclone.ParseTarget(res.Rclone)
			names, err := rclone.Remotes(context.Background())
			if err != nil {
				return fmt.Errorf("the person's rclone could not list its remotes: %w", err)
			}
			if !slices.Contains(names, t.Remote) {
				return fmt.Errorf("%s is not one of the person's rclone remotes (%s)", t.Remote, strings.Join(names, ", "))
			}
			if _, err := resources.Load(r.Paths.Home); err != nil {
				return err
			}
			p.Content = res.Text()
			return nil
		}
		c, err := tools.Load(r.Paths.Home)
		if err != nil {
			return err
		}
		if _, ok := c[res.Server]; !ok {
			return fmt.Errorf("the server %s is not classified yet: propose its tools first (kind: tools, content empty)", res.Server)
		}
		if err := res.CheckTool(c); err != nil {
			return err
		}
		if _, err := resources.Load(r.Paths.Home); err != nil {
			return err
		}
		p.Content = res.Text()
	case Designation:
		if !designate.ValidName(p.Name) {
			return errors.New("a designation's name is lower case letters, digits and -, at most 40")
		}
		d, err := designate.ParseOne(p.Content)
		if err != nil {
			return err
		}
		c, err := tools.Load(r.Paths.Home)
		if err != nil {
			return err
		}
		if err := d.CheckTools(c); err != nil {
			return err
		}
		if _, err := designate.Load(r.Paths.Home); err != nil {
			return err
		}
		// Tried once: the person sees how many items and identifiers it finds, never what.
		find := r.Find
		if find == nil {
			find = designate.Find
		}
		items, dropped, err := find(context.Background(), r.Paths.Home, d)
		if err != nil {
			return fmt.Errorf("tried now: %w", err)
		}
		ids := 0
		for _, it := range items {
			ids += 1 + len(it.Attachments)
		}
		p.Note = say.Say(r.Config.Lang(), "designation_found", len(items), ids, dropped)
		p.Content = d.Text()
	case Sender:
		if !send.ValidName(p.Name) {
			return errors.New("a sender's name is lower case letters, digits and -, at most 40")
		}
		s, err := send.ParseOne(p.Content)
		if err != nil {
			return err
		}
		c, err := tools.Load(r.Paths.Home)
		if err != nil {
			return err
		}
		if err := s.CheckTools(c); err != nil {
			return err
		}
		if _, err := send.Load(r.Paths.Home); err != nil {
			return err
		}
		p.Content = s.Text()
	case Destination:
		o, err := destination.ParseOne(p.Content)
		if err != nil {
			return err
		}
		if o.Resource != "" {
			rs, err := resources.Load(r.Paths.Home)
			if err != nil {
				return err
			}
			if _, ok := rs[o.Resource]; !ok {
				return fmt.Errorf("%s is not one of the person's resources: propose it first", o.Resource)
			}
		}
		d, err := destination.Load(r.Paths.Home)
		if err != nil {
			return err
		}
		if d.Has(o) {
			return fmt.Errorf("%s is already approved", o)
		}
		b, _ := json.Marshal(o)
		p.Name, p.Content = o.String(), string(b)
	case Project:
		if !project.ValidName(p.Name) {
			return errors.New("a project's name is lower case letters, digits and -, at most 40")
		}
		// A folder that is not a repository is a group: the engine finds its repositories (#108).
		pr, err := project.Decode(p.Content)
		if err != nil {
			return err
		}
		if err := pr.Complete(); err != nil {
			return err
		}
		if err := pr.Check(); err != nil {
			return err
		}
		if err := pr.CheckDisk(r.Paths); err != nil {
			return err
		}
		if _, err := project.Load(r.Paths.Home); err != nil {
			return err
		}
		p.Content = pr.Text()
	case Access:
		// A folder of the person's she reads: refused when the engine never gives it, said why (#108).
		p.Name = strings.TrimSpace(p.Name)
		f, err := access.ParseOne(p.Content)
		if err != nil {
			return err
		}
		if err := access.Check(p.Name, f); err != nil {
			return err
		}
		real, err := r.Paths.Folder(p.Name)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is not there", p.Name)
		}
		if err != nil {
			return fmt.Errorf("the engine does not give %w; tell the person why, and offer a folder inside it", err)
		}
		for _, inc := range f.Include {
			file := filepath.Join(real, filepath.FromSlash(inc))
			if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%s is not a file of %s", inc, p.Name)
			}
			if !(access.Given{Path: real}).LeftOut(file) {
				return fmt.Errorf("%s does not look like a secret: nothing to give back", inc)
			}
		}
		if _, err := access.Load(r.Paths.Home); err != nil {
			return err
		}
		p.Content = f.Text()
	case Server:
		return r.checkServer(p)
	case Desktop:
		return r.checkDesktop(p)
	case Command:
		return r.checkCommand(p)
	default:
		return fmt.Errorf("a proposal is a skill, a list item, the style, a server's tools, a resource, a designation, a sender, a project, a destination, a folder (access), a server (server), the desktop (desktop) or a command (command), not %q", p.Kind)
	}
	return nil
}

// Propose checks a proposal, keeps it and shows it to the person in the thread th, with its
// exact difference and Yes / No.
func (r *Rights) Propose(th thread.Thread, p Proposal) (Proposal, error) {
	if err := r.check(&p); err != nil {
		return p, err
	}
	b, err := os.ReadFile(r.File(p))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	p.Before = string(b)
	if p.Kind != List && p.Before == r.after(p) {
		return p, errors.New("this changes nothing")
	}
	p.ID, p.Thread, p.State, p.Created = thread.NewPostID(), th.Name, Waiting, r.now()
	if p.From == "" {
		p.From = FromOperator
	}
	if err := r.update(func(all map[string]*Proposal) error { all[p.ID] = &p; return nil }); err != nil {
		return p, err
	}
	lang := r.Config.Lang()
	head, text := r.shown(p)
	r.Post(door.Command{Type: door.Post, ID: p.ID, Ask: p.ID, Thread: th.Name, Title: th.Title,
		Label: r.label(p), Headline: head, Text: text, Answer: say.Say(lang, "proposal_without_buttons", p.ID),
		Buttons: []door.Button{{Choice: "yes", Label: say.Say(lang, "yes"), Style: "primary"},
			{Choice: "no", Label: say.Say(lang, "no"), Style: "danger"}}})
	return p, nil
}

// label is above a proposal's post: who proposes it.
func (r *Rights) label(p Proposal) string {
	return say.Say(r.Config.Lang(), map[bool]string{true: "proposal_from_reader", false: "proposal_label"}[p.From == FromReader])
}

// shown is a proposal as the person sees it: its headline, then why, what it changes in her
// words (#72), what the engine found, and what a skill lets her do. The exact difference to the
// file is Raw.
func (r *Rights) shown(p Proposal) (string, string) {
	lang := r.Config.Lang()
	head := r.headline(p)
	text := head
	if p.Why != "" {
		text += "\n" + p.Why
	}
	if w := strings.TrimSuffix(r.words(p), "\n"); w != "" {
		text += "\n\n" + w
	}
	// What the engine found when it tried it; an older proposal's note on a sender or a project
	// is in its words now.
	if p.Note != "" && (p.Kind == Designation || p.Kind == Tools) {
		text += "\n\n" + p.Note
	}
	if p.Kind == Skill {
		// What a server lets her do is in the classification, not in the skill: shown with it.
		sk, _ := reader.ParseSkill(p.Name, p.Content)
		can := reader.ServerTools(r.Paths.Home, sk)
		for _, s := range sk.Reads.Servers {
			text += "\n" + say.Say(lang, "propose_server_tools", s, strings.Join(can[s], ", "))
		}
		if w := browser.GivenUp(lang, r.Config.Browser); sk.Browser && w != "" {
			text += "\n" + w
		}
	}
	if p.Kind != Skill && p.Kind != Style {
		text += "\n\n" + say.Say(lang, "words_diff", p.ID)
	}
	return head, text
}

// Raw is the exact difference the proposal makes to its file, as it was shown: what `assistant
// rights show <id>` gives.
func (r *Rights) Raw(p Proposal) string { return Diff(p.Before, r.after(p)) }

// Shown is a proposal waiting for the person, as `assistant rights` shows it: as its post did,
// and the exact difference to its file.
type Shown struct {
	Proposal
	Label    string
	Headline string
	Text     string
	Diff     string
}

// Waiting returns the proposals waiting for the person, oldest first, each shown as its post was.
func (r *Rights) Waiting() ([]Shown, error) {
	var ps []Proposal
	if err := r.update(func(all map[string]*Proposal) error {
		for _, p := range all {
			if p.State == Waiting {
				ps = append(ps, *p)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Created.Before(ps[j].Created) })
	out := make([]Shown, 0, len(ps))
	for _, p := range ps {
		head, text := r.shown(p)
		out = append(out, Shown{Proposal: p, Label: r.label(p), Headline: head, Text: text, Diff: r.Raw(p)})
	}
	return out, nil
}

// Show returns the proposal shown in the post id, whatever its state, as its post showed it and
// with its exact difference: what `assistant rights show <id>` prints.
func (r *Rights) Show(id string) (Shown, bool) {
	p, ok := r.Get(id)
	if !ok {
		return Shown{}, false
	}
	head, text := r.shown(p)
	return Shown{Proposal: p, Label: r.label(p), Headline: head, Text: text, Diff: r.Raw(p)}, true
}

func (r *Rights) headline(p Proposal) string {
	lang := r.Config.Lang()
	switch p.Kind {
	case Skill:
		if p.Before == "" {
			return say.Say(lang, "propose_new_skill", p.Name)
		}
		return say.Say(lang, "propose_skill", p.Name)
	case List:
		if p.Item == "" {
			return say.Say(lang, "propose_items", p.Name)
		}
		return say.Say(lang, "propose_item", p.Item, p.Name)
	case Tools:
		return say.Say(lang, "propose_tools", p.Name)
	case Resource:
		if res, err := resources.ParseOne(p.Content); err == nil && res.Read == resources.ReadYou {
			return say.Say(lang, "propose_resource_you", p.Name)
		}
		return say.Say(lang, "propose_resource", p.Name)
	case Designation:
		return say.Say(lang, "propose_designation", p.Name)
	case Sender:
		return say.Say(lang, "propose_sender", p.Name)
	case Project:
		return say.Say(lang, "propose_project", p.Name)
	case Destination:
		return say.Say(lang, "propose_destination", p.Name)
	case Access:
		f, _ := access.ParseOne(p.Content)
		if a, err := access.Parse([]byte(p.Before)); err == nil {
			if was, had := a.Folders[p.Name]; had {
				if f.Write && !was.Write {
					return say.Say(lang, "propose_access_write", p.Name)
				}
				return say.Say(lang, "propose_access_include", p.Name)
			}
		}
		if f.Write {
			return say.Say(lang, "propose_access_write", p.Name)
		}
		return say.Say(lang, "propose_access", p.Name)
	case Server:
		if _, had := mcpEntry(p.Before, p.Name); had {
			return say.Say(lang, "propose_server_change", p.Name)
		}
		return say.Say(lang, "propose_server", p.Name)
	case Desktop:
		return say.Say(lang, "propose_desktop", p.Name)
	case Command:
		if cs, err := command.Parse([]byte(p.Before)); err == nil {
			if _, had := cs[p.Name]; had {
				return say.Say(lang, "propose_command_change", p.Name)
			}
		}
		return say.Say(lang, "propose_command", p.Name)
	}
	return say.Say(lang, "propose_style")
}

// after is the file once the proposal is applied.
func (r *Rights) after(p Proposal) string {
	if p.Kind == Tools {
		c, err := tools.Parse([]byte(p.Before))
		if err != nil {
			return p.Before // refused before it is shown; written again only as it was
		}
		s, _ := tools.ParseServer(p.Content)
		return c.With(p.Name, s).Text()
	}
	if p.Kind == Resource {
		rs, err := resources.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		res, _ := resources.ParseOne(p.Content)
		return rs.With(p.Name, res).Text()
	}
	if p.Kind == Designation {
		ds, err := designate.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		d, _ := designate.ParseOne(p.Content)
		return ds.With(p.Name, d).Text()
	}
	if p.Kind == Sender {
		ss, err := send.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		s, _ := send.ParseOne(p.Content)
		return ss.With(p.Name, s).Text()
	}
	if p.Kind == Destination {
		d, err := destination.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		o, _ := destination.ParseOne(p.Content)
		return d.With(o).Text()
	}
	if p.Kind == Access {
		a, err := access.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		f, _ := access.ParseOne(p.Content)
		return a.With(p.Name, f).Text()
	}
	if p.Kind == Server {
		s, err := afterServer(p.Before, p.Name, p.Content)
		if err != nil {
			return p.Before
		}
		return s
	}
	if p.Kind == Desktop {
		s, err := afterDesktop(p.Before, p.Content)
		if err != nil {
			return p.Before
		}
		return s
	}
	if p.Kind == Command {
		cs, err := command.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		c, _ := command.ParseOne(p.Content)
		return cs.With(p.Name, c).Text()
	}
	if p.Kind == Project {
		ps, err := project.Parse([]byte(p.Before))
		if err != nil {
			return p.Before
		}
		pr, _ := project.ParseOne(p.Content)
		return ps.With(p.Name, pr).Text()
	}
	if p.Kind != List {
		return p.Content
	}
	before := p.Before
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	if p.Item == "" {
		for _, add := range strings.Split(p.Content, "\n") {
			before += "- " + add + "\n"
		}
		return before
	}
	return before + "- " + p.Item + "\n"
}

// Decide applies the person's click on the post id: yes writes and commits the file, anything
// else changes nothing. It returns false when id is not a waiting proposal.
func (r *Rights) Decide(id, choice string) (bool, error) {
	// Claimed at once: a second click on the same post finds nothing to decide.
	var p Proposal
	found := false
	if err := r.update(func(all map[string]*Proposal) error {
		if q, ok := all[id]; ok && q.State == Waiting {
			p, found = *q, true
			q.State = deciding
		}
		return nil
	}); err != nil || !found {
		return found, err
	}
	if r.Lock != nil {
		unlock, err := r.Lock()
		if err != nil {
			r.update(func(all map[string]*Proposal) error { all[id].State = Waiting; return nil })
			return true, err
		}
		defer unlock()
	}
	state, err := r.apply(p, choice)
	if err != nil {
		state = Waiting // shown again at the next click
	}
	now := r.now()
	errs := []error{err, r.update(func(all map[string]*Proposal) error {
		if q, ok := all[id]; ok {
			q.State = state
			if state != Waiting {
				q.Decided = now
			}
		}
		return nil
	})}
	if state == Waiting {
		return true, errors.Join(errs...)
	}
	lang := r.Config.Lang()
	who := thread.Who(thread.You, p.Thread)
	// Your journal is read by the operator: a reader's item enters it only once you accepted it.
	what := r.headline(p)
	if p.From == FromReader && state != Accepted {
		what = say.Say(lang, "propose_item_hidden", p.Name)
	}
	errs = append(errs, r.Yours.Append(now, who, say.Say(lang, "proposal_"+string(state), what)),
		r.Yours.Commit("a proposal "+string(state)))
	if state == Outdated {
		msg := say.Say(lang, "proposal_outdated_post", r.headline(p))
		r.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: p.Thread, Headline: msg, Text: msg})
	}
	if state == Accepted && p.Kind == Server {
		errs = append(errs, r.toolsOf(p.Name, p.Thread))
	}
	return true, errors.Join(errs...)
}

// toolsOf classifies a server just added from its hints (#20), or proposes its classification on
// a card when its hints do not let the engine do it alone; a server that does not answer is said.
func (r *Rights) toolsOf(name, th string) error {
	t := thread.Thread{Name: th}
	done, err := r.Classify(t, name)
	if err != nil {
		msg := say.Say(r.Config.Lang(), "server_silent", name, oneLine(err.Error()))
		r.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th, Headline: msg, Text: msg})
		return nil
	}
	if done {
		return nil
	}
	if c, err := tools.Load(r.Paths.Home); err == nil {
		if _, had := c[name]; had {
			return nil
		}
	}
	_, err = r.Propose(t, Proposal{Kind: Tools, Name: name, From: FromEngine})
	return err
}

// apply writes the proposal when the person said yes and the file is as it was shown.
func (r *Rights) apply(p Proposal, choice string) (State, error) {
	if choice != "yes" {
		return Refused, nil
	}
	cur, err := os.ReadFile(r.File(p))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Waiting, err
	}
	if string(cur) != p.Before {
		return Outdated, nil
	}
	if err := r.write(p); err != nil {
		return Waiting, err
	}
	return Accepted, nil
}

// write writes the proposal's file and commits it in her folder.
func (r *Rights) write(p Proposal) error {
	path := r.File(p)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(r.after(p)), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	rel, _ := filepath.Rel(r.Paths.Home, path)
	if err := journal.Git(r.Paths.Home, "add", "--", rel); err != nil {
		return err
	}
	return journal.Git(r.Paths.Home, "commit", "-q", "-m", "rights: "+string(p.Kind)+" "+p.Name+" accepted", "--", rel)
}

// Outcomes returns, once, how the operator's proposals in the thread name were decided since
// she last learnt it: kind, name and state only, never a reader's proposal (I7).
func (r *Rights) Outcomes(name string) ([]string, error) {
	var out []string
	err := r.update(func(all map[string]*Proposal) error {
		ids := make([]string, 0, len(all))
		for id := range all {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return all[ids[i]].Created.Before(all[ids[j]].Created) })
		for _, id := range ids {
			p := all[id]
			if p.Thread != name || p.From != FromOperator || p.Told || p.State == Waiting {
				continue
			}
			p.Told = true
			what := string(p.Kind)
			if p.Name != "" {
				what += " " + p.Name
			}
			out = append(out, what+": "+string(p.State))
		}
		return nil
	})
	return out, err
}

// Tell claims, once, the outcome of the operator's proposal id for a turn of hers right after
// the click (#76): false for a reader's or the engine's proposal (I2), one not decided yet, or
// one she already learnt. Its line is what the person's click said.
func (r *Rights) Tell(id string) (Proposal, string, bool, error) {
	var p Proposal
	found := false
	err := r.update(func(all map[string]*Proposal) error {
		q, ok := all[id]
		if !ok || q.From != FromOperator || q.Told || q.State == Waiting || q.State == deciding {
			return nil
		}
		q.Told, p, found = true, *q, true
		return nil
	})
	if !found {
		return p, "", false, err
	}
	what := r.headline(p)
	switch p.State {
	case Accepted:
		return p, "The person accepted your proposal: " + what, true, err
	case Refused:
		return p, "The person declined your proposal: " + what + ". Nothing was written.", true, err
	case Outdated:
		return p, "The person accepted your proposal, but the file had changed since you proposed it: nothing was written. " + what, true, err
	}
	return p, "Your proposal is " + string(p.State) + ": " + what, true, err
}

// Pending says whether id is a proposal waiting for the person's click.
func (r *Rights) Pending(id string) bool {
	found := false
	r.update(func(all map[string]*Proposal) error {
		q, ok := all[id]
		found = ok && q.State == Waiting
		return nil
	})
	return found
}

// ProposeItem shows a reader's proposal to the person: add item to the list. The operator never
// sees it (I7).
func (r *Rights) ProposeItem(th thread.Thread, list, item string) error {
	_, err := r.Propose(th, Proposal{Kind: List, Name: list, Item: item, From: FromReader})
	return err
}

// update changes the proposals under a lock, in the engine's state, out of every run's reach.
func (r *Rights) update(change func(map[string]*Proposal) error) error {
	if err := os.MkdirAll(r.Paths.State, 0o700); err != nil {
		return err
	}
	path := filepath.Join(r.Paths.State, "proposals.json")
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	all := map[string]*Proposal{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &all); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := change(all); err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// Get returns the proposal shown in the post id.
func (r *Rights) Get(id string) (Proposal, bool) {
	var p Proposal
	found := false
	r.update(func(all map[string]*Proposal) error {
		if q, ok := all[id]; ok {
			p, found = *q, true
		}
		return nil
	})
	return p, found
}
