package reader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// ResolveServers checks the servers a skill reads through against her classification, and gives
// the skill their family: a server of family data goes with files or alone, one of family web
// with web or alone (I5). A server that is not classified, or has no tool classified read, is
// refused, and so is a connector: Claude Code loads no connector in a reader's run.
func ResolveServers(home string, sk *Skill) error {
	if len(sk.Reads.Servers) == 0 {
		return nil
	}
	c, err := tools.Load(home)
	if err != nil {
		return err
	}
	servers, err := mcp.Servers(home)
	if err != nil {
		return err
	}
	for _, name := range sk.Reads.Servers {
		if tools.IsConnector(name) {
			return fmt.Errorf("reads server %s: a connector of the account cannot be read by a reader yet; add the service as a server of mcp.json", name)
		}
		if _, ok := servers[name]; !ok {
			return fmt.Errorf("reads server %s: not a server of mcp.json", name)
		}
		s, ok := c[name]
		if !ok {
			return fmt.Errorf("reads server %s: its tools are not classified yet (assistant tools propose %s)", name, name)
		}
		if len(readTools(s)) == 0 {
			return fmt.Errorf("reads server %s: none of its tools is classified read", name)
		}
		fam := Files
		if s.Family == tools.Web {
			fam = Web
		}
		if sk.Reads.Family != "" && sk.Reads.Family != fam {
			return errors.New("a skill reads either the person's data or the open web, never both: the server " + name + " reads " + string(s.Family))
		}
		sk.Reads.Family = fam
	}
	if len(sk.Reads.Resources) == 0 {
		return nil
	}
	rs, err := resources.Load(home)
	if err != nil {
		return err
	}
	for _, ref := range sk.Reads.Resources {
		res, ok := rs[ref.Name]
		if !ok {
			return fmt.Errorf("reads: no resource %s in %s", ref.Name, resources.File)
		}
		if res.Server != ref.Server {
			return fmt.Errorf("reads: the resource %s is on the server %s, not %s", ref.Name, res.Server, ref.Server)
		}
	}
	return nil
}

func readTools(s tools.Server) []string {
	var out []string
	for name, c := range s.Tools {
		if c == tools.Read {
			out = append(out, name)
		}
	}
	return out
}

// ServerTools are, for each server of the skill, its tools classified read: what the person sees
// with a skill's proposal, and the reader in her prompt.
func ServerTools(home string, sk Skill) map[string][]string {
	out := map[string][]string{}
	c, err := tools.Load(home)
	if err != nil {
		return out
	}
	for _, name := range sk.Reads.Servers {
		ts := readTools(c[name])
		slices.Sort(ts)
		out[name] = ts
	}
	return out
}

// MCPDir is where the engine writes the MCP configuration of reader runs, in its state.
const MCPDir = "mcp"

// withServers gives the reader's run her servers, and only them (--strict-mcp-config): the tools
// classified read that the server has now are allowed; every other tool it has now is denied,
// whatever was classified write, never classified, or appeared since (I12). A tool appearing
// between this listing and the run is neither allowed nor denied: Claude Code refuses it in -p,
// where nobody can approve it.
func (r *Readers) withServers(ctx context.Context, spec *run.Spec, sk Skill) error {
	if len(sk.Reads.Servers) == 0 {
		return nil
	}
	c, err := tools.Load(r.Paths.Home)
	if err != nil {
		return err
	}
	all, err := mcp.Servers(r.Paths.Home)
	if err != nil {
		return err
	}
	list := r.ListTools
	if list == nil {
		list = tools.Lister{Home: r.Paths.Home, State: r.Paths.State}.List
	}
	chosen := map[string]mcp.Server{}
	for _, name := range sk.Reads.Servers {
		s, ok := c[name]
		if !ok {
			return fmt.Errorf("the server %s is not classified", name)
		}
		now, err := list(ctx, name)
		if err != nil {
			return err
		}
		allow, deny := s.Rules(name, now)
		if len(allow) == 0 {
			return fmt.Errorf("the server %s has no tool classified read now", name)
		}
		spec.Allow = append(spec.Allow, allow...)
		spec.Deny = append(spec.Deny, deny...)
		chosen[name] = all[name]
	}
	path, err := r.writeMCP(spec.Session.ID, chosen)
	spec.MCPConfig = path
	return err
}

func (r *Readers) writeMCP(session string, servers map[string]mcp.Server) (string, error) {
	dir := filepath.Join(r.Paths.State, MCPDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// A resumed reader keeps hers; the others go after as long as her transcripts.
	old, _ := filepath.Glob(filepath.Join(dir, "reader-*.json"))
	for _, f := range old {
		if info, err := os.Stat(f); err == nil && time.Since(info.ModTime()) > run.TranscriptDays*24*time.Hour {
			os.Remove(f)
		}
	}
	b, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(session, "/.") || session == "" {
		return "", errors.New("bad session id")
	}
	path := filepath.Join(dir, "reader-"+session+".json")
	return path, os.WriteFile(path, b, 0o600)
}
