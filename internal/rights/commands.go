package rights

import (
	"strings"

	"github.com/mattboll/hocus-ada/internal/command"
	"github.com/mattboll/hocus-ada/internal/say"
)

// A command of the person's on a card (#24): she proposes it the first time they ask her to run
// it; the engine writes it in settings/commands.json on their click, and runs it after without
// asking (docs/autonomy.md § 3).

// checkCommand refuses a command she may not propose, and writes it as the file will hold it.
func (r *Rights) checkCommand(p *Proposal) error {
	p.Name = strings.TrimSpace(p.Name)
	c, err := command.ParseOne(p.Content)
	if err != nil {
		return err
	}
	if err := command.Check(p.Name, c); err != nil {
		return err
	}
	if _, err := c.Program(); err != nil {
		return err
	}
	if _, err := command.Load(r.Paths.Home); err != nil {
		return err
	}
	p.Content = c.Text()
	return nil
}

// commandWords is a command's proposal in the person's words.
func commandWords(lang string, p Proposal) string {
	fields := func(c command.Command) []field {
		args := c.Kinds()
		if args == "" {
			args = say.Say(lang, "words_none")
		}
		net := say.Say(lang, "no")
		if c.Network {
			net = say.Say(lang, "yes")
		}
		return []field{
			{"run", say.Say(lang, "cmd_run"), c.Line()},
			{"args", say.Say(lang, "cmd_args"), args},
			{"network", say.Say(lang, "cmd_network"), net},
		}
	}
	now, _ := command.ParseOne(p.Content)
	var was []field
	cs, err := command.Parse([]byte(p.Before))
	old, had := cs[p.Name]
	if err == nil && had {
		was = fields(old)
	}
	means := "cmd_means"
	if now.Network {
		means = "cmd_means_network"
	}
	return fieldsText(lang, fields(now), was, had) + say.Say(lang, means) + "\n"
}
