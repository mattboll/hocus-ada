// Package anticheat checks the anti-cheat rule: nothing specific to a person or to a scene
// enters the engine. The words are kept outside the repository, which would publish them: a file
// named by $HOCUS_ADA_FORBIDDEN_WORDS, a secret in CI. Add to them, never remove one.
package anticheat

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Env names the file of the forbidden words.
const Env = "HOCUS_ADA_FORBIDDEN_WORDS"

// Words reads a word list: one word or phrase per line, # starts a comment line.
func Words(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var words []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		l := strings.TrimSpace(s.Text())
		if l != "" && !strings.HasPrefix(l, "#") {
			words = append(words, strings.ToLower(l))
		}
	}
	return words, s.Err()
}

// Scan returns, for every file under the folders dirs of root, each whole, case-insensitive
// occurrence of a word, as "path:line: word n of the list": never the word itself, which a public
// log would show. A word is whole when no letter, digit, "_" or "-" touches it.
func Scan(root string, dirs, words []string) ([]string, error) {
	var faults []string
	for _, d := range dirs {
		base := filepath.Join(root, d)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			faults = append(faults, find(rel, strings.ToLower(string(b)), words)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return faults, nil
}

func find(name, text string, words []string) []string {
	var faults []string
	for n, w := range words {
		for from := 0; ; {
			i := strings.Index(text[from:], w)
			if i < 0 {
				break
			}
			i += from
			end := i + len(w)
			if !wordRune(lastRune(text[:i])) && !wordRune(firstRune(text[end:])) {
				line := strings.Count(text[:i], "\n") + 1
				faults = append(faults, fmt.Sprintf("%s:%d: word %d of the list", name, line, n+1))
			}
			from = end
		}
	}
	return faults
}

func wordRune(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	if r == utf8.RuneError {
		return ' '
	}
	return r
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return ' '
	}
	return r
}
