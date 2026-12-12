package deposit

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakerclone"
	"github.com/mattboll/hocus-ada/internal/resources"
)

// drive is her folder with two folders of the drive: receipts, written freely and sorted by year;
// tenders, on the person's click, sorted by a form's reference, archives unpacked.
func drive(t *testing.T) (*Deposits, *posts, string) {
	t.Helper()
	d, fc, ps := folder(t, fakeclaude.Script{Result: "DEPOSITED"})
	root := fakerclone.Install(t)
	rs, _ := resources.Load(d.Paths.Home)
	rs = rs.With("receipts", resources.Resource{Rclone: "drive:Receipts", Write: resources.WriteFree, Sort: "{year}"}).
		With("tenders", resources.Resource{Rclone: "drive:Tenders", Write: resources.WriteClick, Sort: "{field:reference}", Unzip: true})
	os.WriteFile(filepath.Join(d.Paths.Home, resources.File), []byte(rs.Text()), 0o600)
	d.Now = func() time.Time { return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() {
		if n := len(fc.Calls(t)); n != 0 {
			t.Errorf("a deposit by rclone started %d runs", n)
		}
	})
	return d, ps, root
}

func TestADepositByRclone(t *testing.T) {
	d, ps, root := drive(t)
	ctx := context.Background()
	file := inboxFile(t, d, "receipt-11.pdf", "%PDF november")
	if err := d.Start(ctx, bike, "bills", "bills", "receipts", file, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "Receipts", "2026", "receipt-11.pdf")); err != nil || string(b) != "%PDF november" {
		t.Fatalf("on the drive: %q %v", b, err)
	}
	if p := ps.last(); !strings.Contains(p.Text, "I put receipt-11.pdf in drive:Receipts/2026: the drive holds exactly it.") {
		t.Errorf("said: %q", p.Text)
	}
	if es := entries(t, d); len(es) != 1 || !strings.Contains(journalText(t, d), "receipt-11.pdf") {
		t.Errorf("registry %v", es)
	}
	// Another content under the same name: a suffix, nothing overwritten.
	os.MkdirAll(filepath.Join(d.Paths.Home, "inbox", "b"), 0o700)
	other := filepath.Join(d.Paths.Home, "inbox", "b", "receipt-11.pdf")
	os.WriteFile(other, []byte("%PDF corrected"), 0o600)
	if err := d.Start(ctx, bike, "bills", "bills", "receipts", other, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Receipts", "2026", "receipt-11 (2).pdf")); string(b) != "%PDF corrected" ||
		!strings.Contains(ps.last().Text, "receipt-11.pdf was taken by another file: it is receipt-11 (2).pdf.") {
		t.Errorf("the second: %q", ps.last().Text)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Receipts", "2026", "receipt-11.pdf")); string(b) != "%PDF november" {
		t.Error("overwritten")
	}
	// A copy that does not hold the file is not a deposit; nor one rclone refuses.
	t.Setenv("FAKE_RCLONE_CORRUPT", "1")
	if err := d.Start(ctx, bike, "bills", "bills", "receipts", inboxFile(t, d, "receipt-12.pdf", "%PDF december"), nil); err != nil {
		t.Fatal(err)
	}
	if p := ps.last(); !strings.Contains(p.Text, "differs") || !strings.Contains(p.Text, "stays in your inbox") {
		t.Errorf("a corrupt copy: %q", p.Text)
	}
	t.Setenv("FAKE_RCLONE_CORRUPT", "")
	t.Setenv("FAKE_RCLONE_FAIL", "quota exceeded")
	d.Start(ctx, bike, "bills", "bills", "receipts", inboxFile(t, d, "receipt-13.pdf", "%PDF january"), nil)
	if p := ps.last(); !strings.Contains(p.Text, "rclone copyto: Failed to copy: quota exceeded") {
		t.Errorf("refused: %q", p.Text)
	}
}

func TestAnArchiveOnTheClick(t *testing.T) {
	d, ps, root := drive(t)
	ctx := context.Background()
	archive := filepath.Join(d.Paths.Home, "inbox", "documents.zip")
	writeZip(t, archive, map[string]string{"rules.pdf": "rules", "annexes/price list.xlsx": "prices", "__MACOSX/x": "junk"})
	values := map[string]string{"reference": "AO-2026-17"}
	if err := d.Start(ctx, bike, "tenders", "tenders", "tenders", archive, values); err != nil {
		t.Fatal(err)
	}
	card := ps.last()
	if !strings.Contains(card.Text, "into drive:Tenders/AO-2026-17") || !strings.Contains(card.Text, "An archive") || len(card.Buttons) != 2 {
		t.Fatalf("the card: %+v", card)
	}
	if _, err := os.Stat(filepath.Join(root, "Tenders")); err == nil {
		t.Fatal("deposited before the click")
	}
	if ok, err := d.Decide(ctx, card.ID, ChoiceDeposit); !ok || err != nil {
		t.Fatalf("decide: %v %v", ok, err)
	}
	for f, want := range map[string]string{"rules.pdf": "rules", "annexes/price list.xlsx": "prices"} {
		if b, err := os.ReadFile(filepath.Join(root, "Tenders", "AO-2026-17", "documents", f)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Tenders", "AO-2026-17", "documents", "__MACOSX")); err == nil {
		t.Error("the archive's junk deposited")
	}
	if !strings.Contains(ps.last().Text, "I put the 2 files of documents.zip in drive:Tenders/AO-2026-17") {
		t.Errorf("said: %q", ps.last().Text)
	}
	// A value that cannot name a folder, or none: nothing is deposited.
	for _, v := range []map[string]string{nil, {"reference": "../up"}, {"reference": "a/b"}} {
		if err := d.Start(ctx, bike, "tenders", "tenders", "tenders", inboxFile(t, d, "x.pdf", "x"+v["reference"]), v); err == nil {
			t.Errorf("%v accepted", v)
		}
	}
	// An archive with a path out of its folder fails, whole.
	bad := filepath.Join(d.Paths.Home, "inbox", "bad.zip")
	writeZip(t, bad, map[string]string{"ok.pdf": "ok", "../../escape.pdf": "out"})
	d.Start(ctx, bike, "tenders", "tenders", "tenders", bad, values)
	d.Decide(ctx, ps.last().ID, ChoiceDeposit)
	if !strings.Contains(ps.last().Text, "a path out of its folder") {
		t.Errorf("bad archive: %q", ps.last().Text)
	}
}

func TestHerDeposit(t *testing.T) {
	d, ps, root := drive(t)
	ctx := context.Background()
	file := inboxFile(t, d, "scan.pdf", "scan")
	rel, _ := filepath.Rel(d.Paths.Home, file)
	if err := d.Hers(ctx, bike, "receipts", rel, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Receipts", "2026", "scan.pdf")); err != nil {
		t.Errorf("not deposited: %v %q", err, ps.last().Text)
	}
	// Her values: on a card, even for a folder written freely.
	rs, _ := resources.Load(d.Paths.Home)
	rs = rs.With("by-client", resources.Resource{Rclone: "drive:Clients", Write: resources.WriteFree, Sort: "{field:client}"})
	os.WriteFile(filepath.Join(d.Paths.Home, resources.File), []byte(rs.Text()), 0o600)
	if err := d.Hers(ctx, bike, "by-client", inboxFile(t, d, "quote.pdf", "q"), map[string]string{"client": "Acme"}); err != nil {
		t.Fatal(err)
	}
	if p := ps.last(); len(p.Buttons) != 2 || !strings.Contains(p.Text, "drive:Clients/Acme") {
		t.Errorf("her values without a card: %+v", p)
	}
	outside := filepath.Join(t.TempDir(), "secret.pdf")
	os.WriteFile(outside, []byte("x"), 0o600)
	for _, c := range [][2]string{{"receipts", outside}, {"receipts", "memory/notes.md"}, {"drop-box", rel}} {
		if err := d.Hers(ctx, bike, c[0], c[1], nil); err == nil {
			t.Errorf("%v accepted", c)
		}
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, content := range files {
		w, _ := z.Create(name)
		w.Write([]byte(content))
	}
	z.Close()
	f.Close()
}
