package rights

import (
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakerclone"
	"github.com/mattboll/hocus-ada/internal/resources"
)

// A folder of the drive is a resource on a card: where, how deposits go, how they are sorted;
// its remote must be one of the person's rclone's (#64).
func TestAFolderOfTheDriveOnACard(t *testing.T) {
	r, posts := setup(t)
	fakerclone.Install(t)
	p, err := r.Propose(bike, Proposal{Kind: Resource, Name: "tenders",
		Content: `{"rclone": "drive:Tenders", "write": "click", "sort": "{field:reference}", "unzip": true}`})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Text, []string{"Where: drive:Tenders, a folder of your drive, through your rclone\n",
		"Files deposited in it: wait for your click\n", "Sorted into: {field:reference}\n",
		"Archives: unpacked first", "checks the drive holds exactly it"}, []string{"How she reads it"})
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if rs, _ := resources.Load(r.Paths.Home); rs["tenders"].Rclone != "drive:Tenders" || !rs["tenders"].Unzip {
		t.Errorf("%+v", rs["tenders"])
	}
	if _, err := r.Propose(bike, Proposal{Kind: Resource, Name: "other", Content: `{"rclone": "elsewhere:x", "write": "free"}`}); err == nil ||
		!strings.Contains(err.Error(), "not one of the person's rclone remotes (drive)") {
		t.Errorf("a remote not there: %v", err)
	}
}
