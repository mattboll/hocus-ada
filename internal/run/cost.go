package run

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/fsutil"
	"github.com/mattboll/hocus-ada/internal/home"
)

// The costs live in the engine's state, outside her folder: no run can lower them (I19).
func costsFile(p home.Paths) string { return filepath.Join(p.State, "costs.tsv") }

const costsHeader = "when\tkind\testimated_cost_usd\tseconds\tfor\n"

func recordCost(p home.Paths, when time.Time, kind string, person bool, cost float64, took time.Duration) error {
	who := "background"
	if person {
		who = "person"
	}
	line := fmt.Sprintf("%s\t%s\t%.4f\t%.0f\t%s\n", when.Format(time.RFC3339), kind, cost, took.Seconds(), who)
	return fsutil.Append(costsFile(p), costsHeader, []byte(line))
}

// Costs returns the estimated cost of the runs of the day of day, per run kind.
func Costs(p home.Paths, day time.Time) (map[string]float64, error) {
	out := map[string]float64{}
	err := eachCost(p, day, func(kind string, v float64, _ bool) { out[kind] += v })
	return out, err
}

// Spent returns the day's estimated cost of background runs and of runs that answered the person.
func Spent(p home.Paths, day time.Time) (background, person float64, err error) {
	err = eachCost(p, day, func(_ string, v float64, forPerson bool) {
		if forPerson {
			person += v
		} else {
			background += v
		}
	})
	return
}

func eachCost(p home.Paths, day time.Time, fn func(kind string, v float64, person bool)) error {
	f, err := os.Open(costsFile(p))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := day.Format("2006-01-02")
	s := bufio.NewScanner(f)
	for s.Scan() {
		c := strings.Split(s.Text(), "\t")
		if len(c) < 3 || !strings.HasPrefix(c[0], prefix) {
			continue
		}
		v, err := strconv.ParseFloat(c[2], 64)
		if err != nil {
			continue
		}
		fn(c[1], v, len(c) > 4 && c[4] == "person")
	}
	return s.Err()
}
