// Package access keeps the folders the person gives her to read (#108): settings/access.json,
// written by the engine on the person's click, beside the older `files` of config.json, which
// still counts. A folder she reads leaves out the files that look like secrets (a .env, a private
// key, a database dump) and those that hold one (a key or a token pasted in, #3), unless the person
// gave one back by name; a folder the engine refuses is dropped alone, and said.
package access

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
)

// File is the folders she reads, in her folder.
const File = "settings/access.json"

// MaxFolders bounds the folders she reads; MaxInclude the files given back in one.
const (
	MaxFolders = 50
	MaxInclude = 50
)

// Folder is one folder she reads.
type Folder struct {
	// Include are the files that look like secrets the person gave her back, by their path in the
	// folder.
	Include []string `json:"include,omitempty"`
	// Write says the person gave it to her for writing too: her file tools and her shell change it,
	// every change kept 30 days so it can be taken back (#22, #23).
	Write bool `json:"write,omitempty"`
}

// Access is settings/access.json: each folder by its path as the person gave it (/… or ~/…).
type Access struct {
	Folders map[string]Folder `json:"folders"`
}

// Secrets are the names of files that look like secrets: left out of a folder she reads.
var Secrets = []string{".env", ".env.*", "*.pem", "*.key", "id_rsa", "id_rsa.*", "id_ed25519", "id_ed25519.*",
	"id_ecdsa", "id_ecdsa.*", "*.p12", "*.pfx", "*.jks", "*.keystore", "*.kdbx", "*.sql", "*.sql.gz", "*.dump",
	".npmrc", ".pypirc", ".netrc", "credentials.json", "*.tfstate", "*.tfstate.backup"}

// Secret says whether a file's name looks like a secret's.
func Secret(name string) bool {
	for _, s := range Secrets {
		if ok, _ := path.Match(s, name); ok {
			return true
		}
	}
	return false
}

// Parse reads settings/access.json, checked.
func Parse(b []byte) (Access, error) {
	a := Access{Folders: map[string]Folder{}}
	if len(bytes.TrimSpace(b)) == 0 {
		return a, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return Access{}, fmt.Errorf("%s: %w", File, err)
	}
	if a.Folders == nil {
		a.Folders = map[string]Folder{}
	}
	if len(a.Folders) > MaxFolders {
		return Access{}, fmt.Errorf("%s: at most %d folders", File, MaxFolders)
	}
	for name, f := range a.Folders {
		if err := Check(name, f); err != nil {
			return Access{}, fmt.Errorf("%s: %w", File, err)
		}
	}
	return a, nil
}

// Check refuses a folder that is not written as one (/… or ~/…), or files given back that are not
// clean paths in it. Whether each is left out (by its name or its content) is checked on the
// proposal, where the file is read (#3).
func Check(name string, f Folder) error {
	if (!strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "~/")) || path.Clean(name) != name {
		return fmt.Errorf("%q is not a folder written /… or ~/…", name)
	}
	if len(f.Include) > MaxInclude {
		return fmt.Errorf("at most %d files given back in a folder", MaxInclude)
	}
	for _, inc := range f.Include {
		if inc == "" || path.IsAbs(inc) || path.Clean(inc) != inc || inc == "." || strings.HasPrefix(inc, "../") || inc == ".." {
			return fmt.Errorf("%q is not a file's path in the folder", inc)
		}
	}
	return nil
}

// ParseOne reads one folder's settings, as a proposal holds them; empty is none given back.
func ParseOne(text string) (Folder, error) {
	var f Folder
	if strings.TrimSpace(text) == "" {
		return f, nil
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return Folder{}, err
	}
	return f, nil
}

// Load reads her folder's settings/access.json; a missing one gives nothing.
func Load(homeDir string) (Access, error) {
	b, err := os.ReadFile(filepath.Join(homeDir, File))
	if errors.Is(err, os.ErrNotExist) {
		return Access{Folders: map[string]Folder{}}, nil
	}
	if err != nil {
		return Access{}, err
	}
	return Parse(b)
}

// Text is the file, as the engine writes it.
func (a Access) Text() string {
	if a.Folders == nil {
		a.Folders = map[string]Folder{}
	}
	b, _ := json.MarshalIndent(a, "", "  ")
	return string(b) + "\n"
}

// Text is one folder's settings, as a proposal holds them.
func (f Folder) Text() string {
	b, _ := json.Marshal(f)
	return string(b)
}

// With is the file with the folder name given, or its settings changed.
func (a Access) With(name string, f Folder) Access {
	out := Access{Folders: map[string]Folder{}}
	for k, v := range a.Folders {
		out.Folders[k] = v
	}
	out.Folders[name] = f
	return out
}

// Without is the file without the folder name.
func (a Access) Without(name string) Access {
	out := Access{Folders: map[string]Folder{}}
	for k, v := range a.Folders {
		if k != name {
			out.Folders[k] = v
		}
	}
	return out
}

// Names are the folders, sorted.
func (a Access) Names() []string {
	out := make([]string, 0, len(a.Folders))
	for k := range a.Folders {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Given is a folder she reads, as the engine resolved it.
type Given struct {
	As      string   // as the person wrote it
	Path    string   // resolved, links followed
	Include []string // the files that look like secrets given back
	Legacy  bool     // from config.json's files
	Project string   // the project whose folder it is, when it is one (#108)
	Write   bool     // given for writing too (#23)
	Held    []string // the files that hold a secret, by their path in it, as the last look found them (#3)
}

// Look looks at the contents of the folders, in one run of ripgrep: each one's Held.
func Look(gs []Given) ([]Given, Found) {
	f := FindIn(Paths(gs)...)
	out := slices.Clone(gs)
	for i := range out {
		out[i].Held = f.Files[out[i].Path]
	}
	return out, f
}

// Refused is a folder the engine does not give her, and why.
type Refused struct{ As, Why string }

// Of returns the folders she reads now: config.json's `files`, settings/access.json, then her
// agents' projects, which she reads too. A folder that is not there is left out; one the engine
// refuses is left out alone, in refused.
func Of(p home.Paths, c home.Config) ([]Given, []Refused, error) {
	a, err := Load(p.Home)
	ps, perr := project.Load(p.Home)
	err = errors.Join(err, perr)
	var out []Given
	var refused []Refused
	seen := map[string]int{}
	add := func(as string, f Folder, legacy bool, proj string) {
		real, err := p.Folder(as)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			refused = append(refused, Refused{As: as, Why: strings.TrimPrefix(err.Error(), as+": ")})
		default:
			// The same folder twice (in files and in access.json) is one, with what each gives back.
			if i, ok := seen[real]; ok {
				for _, inc := range f.Include {
					if !slices.Contains(out[i].Include, inc) {
						out[i].Include = append(out[i].Include, inc)
					}
				}
				out[i].Legacy = out[i].Legacy && legacy
				out[i].Write = out[i].Write || f.Write
				if out[i].Project == "" {
					out[i].Project = proj
				}
				return
			}
			seen[real] = len(out)
			out = append(out, Given{As: as, Path: real, Include: slices.Clone(f.Include), Legacy: legacy, Project: proj, Write: f.Write})
		}
	}
	for _, f := range c.Files {
		add(f, Folder{}, true, "")
	}
	for _, name := range a.Names() {
		add(name, a.Folders[name], false, "")
	}
	for _, name := range ps.Names() {
		add(ps[name].Path, Folder{}, false, name)
	}
	return out, refused, err
}

// Paths are the folders' resolved paths.
func Paths(gs []Given) []string {
	out := make([]string, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.Path)
	}
	return out
}

// LeftOut says whether a file within the folder is left out: its name looks like a secret, or it
// holds one, read now (#3), and the person did not give it back.
func (g Given) LeftOut(file string) bool {
	rel, ok := g.rel(file)
	if !ok || slices.Contains(g.Include, rel) {
		return false
	}
	return g.SecretName(file) || slices.Contains(g.Held, rel) || HoldsSecret(file)
}

// SecretName says whether a file of the folder is left out by its name alone, without reading it.
func (g Given) SecretName(file string) bool {
	rel, ok := g.rel(file)
	if !ok || slices.Contains(g.Include, rel) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if Secret(part) {
			return true
		}
	}
	return false
}

func (g Given) rel(file string) (string, bool) {
	rel, err := filepath.Rel(g.Path, file)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// Writable are the folders given for writing.
func Writable(gs []Given) []Given {
	var out []Given
	for _, g := range gs {
		if g.Write {
			out = append(out, g)
		}
	}
	return out
}

// Denies are Claude Code's rules that keep the files that look like secrets out of her reach in
// the folder: a pattern for each, or, for a pattern a file given back matches, each other file
// of the folder that matches it; and each file that holds a secret, by its path.
func (g Given) Denies() []string {
	var out []string
	for _, s := range Secrets {
		given := false
		for _, inc := range g.Include {
			if ok, _ := path.Match(s, path.Base(inc)); ok {
				given = true
			}
		}
		if !given {
			out = append(out, "Read(/"+g.Path+"/**/"+s+")")
			continue
		}
		for _, f := range matching(g.Path, s, MaxScan) {
			if !slices.Contains(g.Include, f) {
				out = append(out, "Read(/"+g.Path+"/"+f+")")
			}
		}
	}
	for _, f := range g.Held {
		if !slices.Contains(g.Include, f) && !slices.Contains(out, "Read(/"+g.Path+"/"+f+")") {
			out = append(out, "Read(/"+g.Path+"/"+f+")")
		}
	}
	return out
}

// MaxScan bounds the files the engine looks at in a folder.
const MaxScan = 200000

// skip are folders the engine does not walk into: what tools rebuild, and git's own.
var skip = []string{".git", "node_modules", ".venv", "venv", "__pycache__", ".gradle", ".idea", "target", "build", "dist", ".cache"}

// matching are the files of dir whose name matches pattern, by their path in it.
func matching(dir, pattern string, limit int) []string {
	var out []string
	n := 0
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > limit {
			return filepath.SkipAll
		}
		if e.IsDir() && p != dir && slices.Contains(skip, e.Name()) {
			return filepath.SkipDir
		}
		if ok, _ := path.Match(pattern, e.Name()); ok && !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Summary is what a folder holds, as a card says it.
type Summary struct {
	Files   int
	Bytes   int64
	Repos   int      // git repositories in it, itself included
	Secrets []string // files that look like secrets, by their path in it
	Held    []string // files that hold a secret and whose name does not say so, by their path in it
	More    bool     // the folder holds more than the engine looked at
	Missing bool     // ripgrep is not installed: the contents were not read
	Stopped bool     // the look at the contents stopped at its deadline: Held is what it found until then
}

// Scan looks at what the folder holds, at most MaxScan entries.
func Scan(dir string) Summary {
	var s Summary
	n := 0
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > MaxScan {
			s.More = true
			return filepath.SkipAll
		}
		if e.IsDir() {
			if e.Name() == ".git" {
				s.Repos++
				return filepath.SkipDir
			}
			if p != dir && slices.Contains(skip, e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		s.Files++
		if info, err := e.Info(); err == nil {
			s.Bytes += info.Size()
		}
		if Secret(e.Name()) {
			rel, _ := filepath.Rel(dir, p)
			s.Secrets = append(s.Secrets, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(s.Secrets)
	f := FindIn(dir)
	s.Missing, s.Stopped = f.Missing, f.Stopped
	for _, h := range f.Files[dir] {
		if !slices.Contains(s.Secrets, h) {
			s.Held = append(s.Held, h)
		}
	}
	return s
}

// Left are the files of the folder left out, by their path in it: those that look like secrets by
// their name, then those that hold one, without the files given back.
func (s Summary) Left(include []string) (byName, byContent []string) {
	for _, f := range s.Secrets {
		if !slices.Contains(include, f) {
			byName = append(byName, f)
		}
	}
	for _, f := range s.Held {
		if !slices.Contains(include, f) {
			byContent = append(byContent, f)
		}
	}
	return byName, byContent
}
