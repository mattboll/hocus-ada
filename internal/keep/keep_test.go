package keep

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/resources"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestCheck(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "inbox"), 0o700)
	os.WriteFile(filepath.Join(home, "inbox", "report.pdf"), []byte("%PDF"), 0o600)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(outside, []byte("x"), 0o600)
	os.Symlink(outside, filepath.Join(home, "inbox", "link.txt"))
	mine := resources.Resources{
		"budget": {Server: "sheets", ID: "sheet-1", Read: resources.ReadYou, Write: resources.WriteClick},
		"shared": {Server: "sheets", ID: "sheet-2", Read: resources.ReadOutside, Write: resources.WriteClick},
		"other":  {Server: "drive", ID: "sheet-3", Read: resources.ReadYou, Write: resources.WriteClick},
	}
	rule := tools.KeepRule{"sheet": tools.Resource, "values": tools.Value, "body": tools.Text, "file": tools.Path}
	for args, want := range map[string]string{
		// Covered.
		`{"sheet": "sheet-1", "values": [["Bell", 12, -3.5, "-4", " +12.5", true, null]]}`: "",
		`{"values": {"note": "a plain note"}}`:                                             "",
		`{"body": "Hello,\n\nif a < b, see you at 5.\nM."}`:                                "",
		`{"file": "` + filepath.Join(home, "inbox", "report.pdf") + `"}`:                   "",
		`{"sheet": null}`: "",
		`{}`:              "",
		// Not covered.
		`[]`:                         "not an object",
		`"x"`:                        "not an object",
		`{"to": "anna@example.com"}`: "to: the rule does not name",
		`{"values": [["=IMAGE(\"https://x/1\")"]]}`:                         "values: a formula",
		`{"values": [["  =1+1"]]}`:                                          "values: a formula",
		`{"values": ["@SUM(A1)"]}`:                                          "values: a formula",
		`{"values": {"=HYPERLINK(1)": 1}}`:                                  "values: a formula",
		`{"values": ["+33 6 12 34 56"]}`:                                    "values: a formula",
		`{"values": "+A1"}`:                                                 "values: a formula",
		`{"body": "<img src=https://x/p.png>"}`:                             "body: markup",
		`{"body": "Hi</p>"}`:                                                "body: markup",
		`{"body": "Hi ![](https://x/p.png)"}`:                               "body: an image",
		`{"sheet": "sheet-2"}`:                                              "sheet: not one of her resources",
		`{"sheet": "sheet-3"}`:                                              "sheet: not one of her resources",
		`{"sheet": ["sheet-1"]}`:                                            "sheet: a resource is its id",
		`{"file": "` + outside + `"}`:                                       "file: not under her folder",
		`{"file": "` + filepath.Join(home, "inbox", "link.txt") + `"}`:      "file: not under her folder",
		`{"file": "` + filepath.Join(home, "inbox") + `"}`:                  "file: not a file",
		`{"file": "` + home + `"}`:                                          "file: not under her folder",
		`{"file": "` + filepath.Join(home, "inbox", "..", "..", "x") + `"}`: "file: no such file",
		`{"file": "inbox/report.pdf"}`:                                      "file: not an absolute path",
		`{"file": 3}`:                                                       "file: a path is a string",
	} {
		err := Check(home, mine, "sheets", rule, []byte(args))
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", args, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
	if err := Check(home, mine, "sheets", nil, []byte(`{}`)); err == nil {
		t.Error("no rule covered a call")
	}
}
