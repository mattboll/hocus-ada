package registry

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEntriesComeBackInOrder(t *testing.T) {
	r := Open(t.TempDir())
	nov := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for _, e := range []Entry{
		{At: dec, From: Reader, Name: "sort-files", Values: map[string]any{"kind": "receipt"}},
		{At: nov, From: Mission, Name: "price-check", Values: map[string]any{"amount": "12.50 EUR"}, Rejected: []string{"shop"}},
	} {
		if err := r.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	all, err := r.Since(time.Time{})
	if err != nil || len(all) != 2 {
		t.Fatalf("%v %v", all, err)
	}
	if all[0].Name != "price-check" || all[1].Name != "sort-files" || all[0].Rejected[0] != "shop" {
		t.Errorf("order or content: %+v", all)
	}
	since, _ := r.Since(dec)
	if len(since) != 1 || since[0].Name != "sort-files" {
		t.Errorf("since: %+v", since)
	}
	last, ok, _ := r.Last(Mission, "price-check")
	if !ok || last.Values["amount"] != "12.50 EUR" {
		t.Errorf("last: %+v %v", last, ok)
	}
	if _, ok, _ := r.Last(Reader, "price-check"); ok {
		t.Error("Last mixed origins")
	}
	for _, f := range []string{"2026-11.jsonl", "2026-12.jsonl"} {
		if _, err := os.Stat(filepath.Join(r.Path(), f)); err != nil {
			t.Error(err)
		}
	}
}

func TestABadEntryIsRefused(t *testing.T) {
	r := Open(t.TempDir())
	for _, e := range []Entry{
		{From: "outside", Name: "x"},
		{From: Reader, Name: "Bad Name"},
		{From: Reader, Name: ""},
	} {
		if r.Record(e) == nil {
			t.Errorf("%+v was recorded", e)
		}
	}
}

func TestWritersDoNotInterleave(t *testing.T) {
	r := Open(t.TempDir())
	long := strings.Repeat("x", 100_000)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Record(Entry{From: Watch, Name: "watch", Values: map[string]any{"about": long}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	all, err := r.Since(time.Time{})
	if err != nil || len(all) != 20 {
		t.Fatalf("%d entries, %v", len(all), err)
	}
}

func TestAnUnreadableLineIsSkipped(t *testing.T) {
	r := Open(t.TempDir())
	r.Record(Entry{At: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), From: Dream, Name: "dream"})
	f, _ := os.OpenFile(filepath.Join(r.Path(), "2026-01.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("edited by hand\n")
	f.Close()
	if all, err := r.Since(time.Time{}); err != nil || len(all) != 1 {
		t.Errorf("%v %v", all, err)
	}
}
