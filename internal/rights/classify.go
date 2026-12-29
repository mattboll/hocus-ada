package rights

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/say"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Classify applies, without a card, the classes a server's tools get from what the server says of
// them (#20), when that can put no open web in her run (tools.Auto): for a server not classified
// yet, or one classified exactly as the engine proposed it before keep was drawn from the hints.
// The person is told in one line, in the thread th, and corrects it by telling her. It returns
// whether it wrote; false with no error is a server the person classifies on a card. The caller
// holds her folder's lock.
func (r *Rights) Classify(th thread.Thread, name string) (bool, error) {
	if !tools.ValidServer(name) {
		return false, fmt.Errorf("%q is not a server's name", name)
	}
	c, err := tools.Load(r.Paths.Home)
	if err != nil {
		return false, err
	}
	old, had := c[name]
	if had && (old.Family != tools.Data || len(old.Keep) > 0) {
		return false, nil // the person's, not the engine's: never touched
	}
	now, err := r.list(name)
	if err != nil {
		return false, err
	}
	s := tools.Propose(now)
	if had && !old.Untouched(now) || !tools.Auto(now, s) {
		return false, nil
	}
	if had && old.Text() == s.Text() {
		return false, nil
	}
	path := filepath.Join(r.Paths.Home, tools.File)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(path+".tmp", []byte(c.With(name, s).Text()), 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return false, err
	}
	if err := journal.Git(r.Paths.Home, "add", "--", tools.File); err != nil {
		return false, err
	}
	if err := journal.Git(r.Paths.Home, "commit", "-q", "-m", "rights: tools "+name+" classified from its hints", "--", tools.File); err != nil {
		return false, err
	}
	lang := r.Config.Lang()
	key := "tools_auto"
	if had {
		key = "tools_auto_again"
	}
	msg := say.Say(lang, key, name, counts(lang, s))
	r.Post(door.Command{Type: door.Post, ID: thread.NewPostID(), Thread: th.Name, Title: th.Title, Headline: msg, Text: msg})
	now2 := r.now()
	return true, errors.Join(r.Yours.Append(now2, thread.Who(thread.You, th.Name), msg), r.Yours.Commit("a server classified from its hints"))
}

// counts is how many tools of each class a classification has, in the person's words.
func counts(lang string, s tools.Server) string {
	n := map[tools.Class]int{}
	for _, c := range s.Tools {
		n[c]++
	}
	var parts []string
	for _, c := range tools.Classes {
		if n[c] > 0 {
			parts = append(parts, say.Say(lang, "tools_count_"+string(c), n[c]))
		}
	}
	return strings.Join(parts, ", ")
}

func oneLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}
