// Package reader runs the readers: a reader reads what her skill allows, in one family (I5),
// writes to the person, and returns a form the engine validates (I6). She has no tool that acts
// (I4), and nothing she writes reaches the operator (I2) (docs/architecture.md § 3.3, § 6, § 7).
package reader

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/schedule"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// SkillsDir is where her skills are, in her folder; only the engine writes there (I10).
const SkillsDir = "memory/skills"

// Family is what a reader reads: one of the two, never both (I5).
type Family string

const (
	Files Family = "files" // the person's data: read-only file tools on given paths, no network
	Web   Family = "web"   // the open web: search and fetch, nothing private
)

// Reads is what a skill lets a reader read.
type Reads struct {
	Family  Family
	Globs   []string // Files: absolute paths or globs, "~/" expanded
	Domains []string // Web: the domains she may fetch from; any when empty
	// Servers are her MCP servers the reader reads through, with their tools classified read
	// only; a server's family, in settings/tools.json, is the skill's (ResolveServers).
	Servers []string
	// Resources are resources of settings/resources.json on those servers, whose identifiers the
	// reader is given. That she reads only them is instructed: a server's tool is not bounded to
	// an argument.
	Resources []Resource
	// Source is a folder of public code a web run also reads, with the file tools, as the folder
	// it works in: the engine's, for improving. Set by the engine only, never by a skill's text;
	// her folder and the engine's state are denied to that run.
	Source string
}

// Resource is a resource a skill names, on one of its servers.
type Resource struct {
	Name   string
	Server string
}

// Skill tells a reader what she may read and the form she fills in.
type Skill struct {
	Name        string
	Description string
	Reads       Reads
	Form        form.Form
	Schedule    string // a mission's schedule: the clock starts it (internal/schedule)
	Thread      string // where a mission's messages go; the general thread when empty
	Brief       string // a mission's brief: what to do, in the person's words as the operator wrote them
	Minutes     int    // how long her run may take, for the engine's own readers; Timeout when 0
	Browser     bool   // she works in her own browser, on the domains of her reads (§ 3.8)
	Sends       string // an older skill's sender: refused when loaded (ErrDrafts)
	Deposits    string // the resource of settings/resources.json her form's file goes to (§ 3.9)
}

// Downloads is the folder a browser skill's file field names: the run's downloads folder.
const Downloads = "downloads"

// MaxBrief is the longest brief a skill holds.
const MaxBrief = 4000

var (
	skillNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	domainRE    = regexp.MustCompile(`^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)+$`)
)

// Reserved are the names of the readers built into the engine: no skill takes them.
var Reserved = []string{"watch", "imagine"}

// ValidName says whether name can name a skill.
func ValidName(name string) bool {
	return skillNameRE.MatchString(name) && !slices.Contains(Reserved, name)
}

// SkillPath is the file of the skill name in the folder home.
func SkillPath(home, name string) string {
	return filepath.Join(home, SkillsDir, name+".md")
}

// LoadSkill reads and parses the skill name of the folder home.
func LoadSkill(home, name string) (Skill, error) {
	if !ValidName(name) {
		return Skill{}, fmt.Errorf("%q cannot name a skill", name)
	}
	b, err := os.ReadFile(SkillPath(home, name))
	if err != nil {
		return Skill{}, err
	}
	sk, err := ParseSkill(name, string(b))
	if err != nil {
		return sk, err
	}
	if sk.Reads.Family == Files {
		return sk, ErrYourData
	}
	if err := CheckDeposits(home, sk); err != nil {
		return sk, err
	}
	if err := ResolveServers(home, &sk); err != nil {
		return sk, err
	}
	if sk.Reads.Family == Files {
		return sk, ErrYourData
	}
	if sk.Sends != "" {
		return sk, ErrDrafts
	}
	return sk, nil
}

// ErrDrafts refuses a skill that drafts for a sender: the operator calls the sender's tool
// herself, and the engine shows the call to the person as a card (docs/architecture.md § 3.5).
var ErrDrafts = errors.New("a skill no longer drafts: to send, the operator calls the sender's tool, shown to the person as a card; the skill is to remove")

// ErrYourData refuses a skill of the person's data: she reads it herself now (docs/architecture.md
// § 3.3). Only the engine's own readers read the person's files (the watch).
var ErrYourData = errors.New("a skill of the person's data is refused: the operator reads their data herself now; the skill is to remove")

// Refused lists the skills of the folder home that are refused because they read the person's
// data or draft for a sender, by name, for the person to remove. Nothing is deleted.
func Refused(home string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(home, SkillsDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() || !ValidName(name) {
			continue
		}
		if _, err := LoadSkill(home, name); errors.Is(err, ErrYourData) || errors.Is(err, ErrDrafts) {
			out = append(out, name)
		}
	}
	return out, nil
}

// CheckDeposits checks that the resource the skill deposits in is in settings/resources.json, with
// the tool that writes it.
func CheckDeposits(home string, sk Skill) error {
	if sk.Deposits == "" {
		return nil
	}
	rs, err := resources.Load(home)
	if err != nil {
		return err
	}
	res, ok := rs[sk.Deposits]
	switch {
	case !ok:
		return fmt.Errorf("the skill %s deposits in %s, which is not a resource of %s", sk.Name, sk.Deposits, resources.File)
	case res.Rclone != "":
		// A sort names typed fields of the form only (#64).
		names, _ := resources.SortFields(res.Sort)
		for _, n := range names {
			i := slices.IndexFunc(sk.Form, func(f form.Field) bool { return f.Name == n })
			if i < 0 || !slices.Contains(SortKinds, sk.Form[i].Kind) {
				return fmt.Errorf("the resource %s sorts by the field %s: the skill's form needs it, of kind id, choice, date, month or integer", sk.Deposits, n)
			}
		}
	case res.Tool == "":
		return fmt.Errorf("the resource %s names no tool that writes it: a deposit needs one", sk.Deposits)
	}
	return nil
}

// SortKinds are the kinds of fields an rclone destination's sort may name.
var SortKinds = []form.Kind{form.ID, form.Choice, form.Date, form.Month, form.Integer}

// SortValues are the form's validated values a sort may name, as text.
func SortValues(sk Skill, values map[string]any) map[string]string {
	out := map[string]string{}
	for _, f := range sk.Form {
		if v, ok := values[f.Name]; ok && v != nil && slices.Contains(SortKinds, f.Kind) {
			out[f.Name] = fmt.Sprint(v)
		}
	}
	return out
}

// DepositField is the file field of a skill that deposits: its only one.
func DepositField(sk Skill) string {
	for _, f := range sk.Form {
		if f.Kind == form.File {
			return f.Name
		}
	}
	return ""
}

// ParseSkill parses a skill: a small fixed format, keys at the start of a line, the form's fields
// and the reads' entries on indented lines below their key, "#" starting a comment.
//
//	description: sort the PDFs that arrive in Downloads
//	reads: files ~/Downloads/*.pdf
//	form:
//	  file:  file in ~/Downloads
//	  kind:  choice [receipt, quote, other]
func ParseSkill(name, text string) (Skill, error) {
	sk := Skill{Name: name}
	if !ValidName(name) {
		return sk, fmt.Errorf("%q cannot name a skill", name)
	}
	var reads []string
	seen := map[string]bool{}
	key := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	var brief []string
	for n := 1; sc.Scan(); n++ {
		raw := sc.Text()
		// A brief is text: its lines are kept as written, "#" included.
		if key == "brief" && (strings.TrimSpace(raw) == "" || raw[0] == ' ' || raw[0] == '\t') {
			brief = append(brief, strings.TrimSpace(raw))
			continue
		}
		line := stripComment(raw)
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			item := strings.TrimSpace(line)
			switch key {
			case "form":
				fname, spec, ok := strings.Cut(item, ":")
				if !ok {
					return sk, fmt.Errorf("line %d: a field is \"name: type\"", n)
				}
				fname = strings.TrimSpace(fname)
				if seen[fname] {
					return sk, fmt.Errorf("line %d: the field %q twice", n, fname)
				}
				seen[fname] = true
				f, err := form.ParseField(fname, spec)
				if err != nil {
					return sk, fmt.Errorf("line %d: %w", n, err)
				}
				sk.Form = append(sk.Form, f)
			case "reads":
				reads = append(reads, strings.TrimSpace(strings.TrimPrefix(item, "- ")))
			default:
				return sk, fmt.Errorf("line %d: an indented line belongs under form or reads", n)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return sk, fmt.Errorf("line %d: expected \"key: value\"", n)
		}
		key, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if seen["key:"+key] {
			return sk, fmt.Errorf("line %d: %s twice", n, key)
		}
		seen["key:"+key] = true
		switch key {
		case "description":
			sk.Description = v
		case "schedule":
			if _, err := schedule.Parse(v); err != nil {
				return sk, fmt.Errorf("line %d: %w", n, err)
			}
			sk.Schedule = v
		case "thread":
			if !skillNameRE.MatchString(v) {
				return sk, fmt.Errorf("line %d: %q cannot name a thread", n, v)
			}
			sk.Thread = v
		case "sends":
			sk.Sends = v // refused when loaded (ErrDrafts), after ErrYourData
		case "deposits":
			if !resources.ValidName(v) {
				return sk, fmt.Errorf("line %d: %q cannot name a resource", n, v)
			}
			sk.Deposits = v
		case "browser":
			switch v {
			case "yes":
				sk.Browser = true
			case "no":
			default:
				return sk, fmt.Errorf("line %d: browser: yes or no", n)
			}
		case "brief":
			if v != "" {
				brief = append(brief, v)
			}
		case "reads":
			if v != "" {
				reads = append(reads, v)
			}
		case "form":
			if v != "" {
				return sk, fmt.Errorf("line %d: the form's fields go on the lines below it", n)
			}
		default:
			return sk, fmt.Errorf("line %d: unknown key %q", n, key)
		}
	}
	sk.Brief = strings.TrimSpace(strings.Join(brief, "\n"))
	if len(sk.Brief) > MaxBrief {
		return sk, fmt.Errorf("the brief is longer than %d characters", MaxBrief)
	}
	if sk.Description == "" {
		return sk, errors.New("a skill needs a description")
	}
	if len(sk.Form) == 0 {
		return sk, errors.New("a skill needs a form")
	}
	r, err := parseReads(reads)
	if err != nil {
		return sk, err
	}
	sk.Reads = r
	if sk.Browser && (r.Family != Web || len(r.Domains) == 0 || len(r.Servers) > 0) {
		return sk, errors.New("a skill with a browser reads web <its domains>, and nothing else")
	}
	files := 0
	for _, f := range sk.Form {
		if f.Kind == form.File && f.Dir == Downloads && !sk.Browser {
			return sk, fmt.Errorf("the field %s: file in downloads is for a skill with a browser", f.Name)
		}
		if f.Kind == form.File {
			files++
		}
	}
	if sk.Deposits != "" && files != 1 {
		return sk, errors.New("a skill that deposits has one file field: the file it deposits")
	}
	return sk, nil
}

// stripComment removes a comment: a line starting with "#", or " # " and what follows.
func stripComment(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return ""
	}
	if i := strings.Index(line, " # "); i >= 0 {
		line = line[:i]
	}
	return strings.TrimRight(line, " \t")
}

func parseReads(entries []string) (Reads, error) {
	var r Reads
	if len(entries) == 0 {
		return r, errors.New("a skill needs reads: files <paths>, web [domains] or server <name>")
	}
	for _, e := range entries {
		word, rest, _ := strings.Cut(e, " ")
		if word == "server" {
			name, res, hasRes := strings.Cut(strings.TrimSpace(rest), " resource ")
			name = strings.TrimSpace(name)
			if !tools.ValidServer(name) {
				return r, fmt.Errorf("reads %q: server <name> [resource <name>, <name>], one server a line", e)
			}
			if slices.Contains(r.Servers, name) {
				return r, fmt.Errorf("reads: the server %s twice", name)
			}
			r.Servers = append(r.Servers, name)
			if !hasRes {
				continue
			}
			for _, x := range strings.Split(res, ",") {
				x = strings.TrimSpace(x)
				if !resources.ValidName(x) {
					return r, fmt.Errorf("reads %q: %q is not a resource's name", e, x)
				}
				for _, have := range r.Resources {
					if have.Name == x {
						return r, fmt.Errorf("reads: the resource %s twice", x)
					}
				}
				r.Resources = append(r.Resources, Resource{Name: x, Server: name})
			}
			continue
		}
		fam := Family(word)
		if fam != Files && fam != Web {
			return r, fmt.Errorf("reads %q: files <paths>, web [domains] or server <name>", e)
		}
		if r.Family != "" && r.Family != fam {
			return r, errors.New("a skill reads either the person's data or the open web, never both")
		}
		r.Family = fam
		for _, x := range strings.Split(rest, ",") {
			x = strings.TrimSpace(x)
			if x == "" {
				continue
			}
			switch fam {
			case Files:
				g, err := globPath(x)
				if err != nil {
					return r, err
				}
				r.Globs = append(r.Globs, g)
			case Web:
				if !domainRE.MatchString(x) {
					return r, fmt.Errorf("reads web: %q is not a domain", x)
				}
				r.Domains = append(r.Domains, x)
			}
		}
	}
	if r.Family == Files && len(r.Globs) == 0 {
		return r, errors.New("reads files: which paths?")
	}
	return r, nil
}

// globPath checks a path of a files skill and expands its "~/".
func globPath(g string) (string, error) {
	switch {
	case strings.ContainsAny(g, "{}"):
		return "", fmt.Errorf("reads files: %q: no braces", g)
	case strings.Contains("/"+g+"/", "/../"):
		return "", fmt.Errorf("reads files: %q: no ..", g)
	case strings.HasPrefix(g, "~/"):
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(user, g[2:]), nil
	case strings.HasPrefix(g, "/"):
		return filepath.Clean(g), nil
	}
	return "", fmt.Errorf("reads files: %q: an absolute path or one starting with ~/", g)
}
