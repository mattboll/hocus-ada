// Package event reads, on a project's forge, the events a standing instruction answers (#103): a
// CI run that failed on the default branch, a review that asks for changes. The engine reads
// them itself, with the project's token, and keeps typed values only: numbers, a commit's hash, a
// branch's name, links it builds. No text written on the forge (a title, a comment, a log) is
// read: the agent reads it, being the exposed one (docs/architecture.md § 3.6).
package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	fg "github.com/mattboll/hocus-ada/internal/forge"
	"github.com/mattboll/hocus-ada/internal/project"
)

// The forges the engine reads.
const (
	GitHub = fg.GitHub
	GitLab = fg.GitLab
)

// Event is one event, as typed values.
type Event struct {
	Kind   string // project.CIFailed or project.ChangesRequested
	Forge  string
	Host   string
	Repo   string // owner/name, or group/…/name
	Branch string // the default branch for a CI run; the pull or merge request's branch for a review
	Run    int64  // a CI run's (or pipeline's) id
	SHA    string // its commit
	Number int64  // a pull or merge request's number
	Review int64  // a review's id (GitHub), or its reviewer's (GitLab)
}

// Key names the event once: the engine starts at most one agent for it.
func (e Event) Key() string {
	switch e.Kind {
	case project.CIFailed:
		return fmt.Sprintf("%s:%d", e.Kind, e.Run)
	default:
		return fmt.Sprintf("%s:%d:%d", e.Kind, e.Number, e.Review)
	}
}

// URL is the event's page on the forge, built by the engine from typed values.
func (e Event) URL() string {
	base := "https://" + e.Host + "/" + e.Repo
	switch {
	case e.Forge == GitHub && e.Kind == project.CIFailed:
		return fmt.Sprintf("%s/actions/runs/%d", base, e.Run)
	case e.Forge == GitHub:
		return fmt.Sprintf("%s/pull/%d", base, e.Number)
	case e.Kind == project.CIFailed:
		return fmt.Sprintf("%s/-/pipelines/%d", base, e.Run)
	default:
		return fmt.Sprintf("%s/-/merge_requests/%d", base, e.Number)
	}
}

// Lines are the event's values, one a line, as the agent gets them after its standing instruction.
func (e Event) Lines() string {
	var b strings.Builder
	what := map[string]string{project.CIFailed: "a CI run failed on the default branch",
		project.ChangesRequested: "a review asks for changes"}[e.Kind]
	fmt.Fprintf(&b, "- event: %s\n- repository: %s, on %s\n- branch: %s\n", what, e.Repo, e.Host, e.Branch)
	if e.Kind == project.CIFailed {
		fmt.Fprintf(&b, "- run: %d\n- commit: %s\n", e.Run, e.SHA)
	} else {
		fmt.Fprintf(&b, "- request: %d\n", e.Number)
	}
	fmt.Fprintf(&b, "- link: %s\n", e.URL())
	return b.String()
}

var (
	shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Remote is a project's forge, read from its repository's origin (package forge).
type Remote = fg.Remote

// ParseRemote and RemoteOf read a repository's origin (package forge).
var (
	ParseRemote = fg.ParseRemote
	RemoteOf    = fg.RemoteOf
)

// Forges reads the events of a forge, with a project's token.
type Forges struct {
	// API is a forge's API at host; by default https://api.github.com, https://<host>/api/v4.
	API    func(forge, host string) string
	Client *http.Client
}

func (f Forges) api(forge, host string) string {
	if f.API != nil {
		return f.API(forge, host)
	}
	if forge == GitHub {
		return "https://api.github.com"
	}
	return "https://" + host + "/api/v4"
}

// MaxBody bounds what the engine reads of an answer from a forge.
const MaxBody = 4 << 20

// get reads one answer of the forge's API as JSON into v.
func (f Forges) get(ctx context.Context, r Remote, token, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.api(r.Forge, r.Host)+path, nil)
	if err != nil {
		return err
	}
	if r.Forge == GitHub {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/vnd.github+json")
	} else {
		req.Header.Set("PRIVATE-TOKEN", token)
	}
	c := f.Client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d to %s", r.Host, resp.StatusCode, strings.SplitN(path, "?", 2)[0])
	}
	return json.NewDecoder(io.LimitReader(resp.Body, MaxBody)).Decode(v)
}

// Read returns the events of the kinds asked, on the repository r whose default branch is branch:
// the failed CI runs of its last ones, and the reviews asking for changes on its open requests.
// A value that does not type-check drops its event, never the others.
func (f Forges) Read(ctx context.Context, r Remote, branch, token string, kinds []string) ([]Event, error) {
	var out []Event
	var errs []error
	for _, k := range kinds {
		var evs []Event
		var err error
		switch {
		case k == project.CIFailed && r.Forge == GitHub:
			evs, err = f.githubRuns(ctx, r, branch, token)
		case k == project.CIFailed:
			evs, err = f.gitlabPipelines(ctx, r, branch, token)
		case k == project.ChangesRequested && r.Forge == GitHub:
			evs, err = f.githubReviews(ctx, r, token)
		case k == project.ChangesRequested:
			evs, err = f.gitlabReviews(ctx, r, token)
		}
		out = append(out, evs...)
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// Recent is how many of the last runs, and of the open requests, are read each time.
const Recent = 20

func (f Forges) githubRuns(ctx context.Context, r Remote, branch, token string) ([]Event, error) {
	var page struct {
		Runs []struct {
			ID         int64  `json:"id"`
			SHA        string `json:"head_sha"`
			Branch     string `json:"head_branch"`
			Conclusion string `json:"conclusion"`
		} `json:"workflow_runs"`
	}
	q := url.Values{"branch": {branch}, "status": {"completed"}, "per_page": {strconv.Itoa(Recent)}}
	if err := f.get(ctx, r, token, "/repos/"+r.Repo+"/actions/runs?"+q.Encode(), &page); err != nil {
		return nil, err
	}
	var out []Event
	for _, x := range page.Runs {
		if x.Conclusion == "failure" && x.ID > 0 && shaRE.MatchString(x.SHA) && x.Branch == branch {
			out = append(out, Event{Kind: project.CIFailed, Forge: r.Forge, Host: r.Host, Repo: r.Repo, Branch: branch, Run: x.ID, SHA: x.SHA})
		}
	}
	return out, nil
}

func (f Forges) gitlabPipelines(ctx context.Context, r Remote, branch, token string) ([]Event, error) {
	var page []struct {
		ID     int64  `json:"id"`
		SHA    string `json:"sha"`
		Ref    string `json:"ref"`
		Status string `json:"status"`
	}
	q := url.Values{"ref": {branch}, "per_page": {strconv.Itoa(Recent)}}
	if err := f.get(ctx, r, token, "/projects/"+url.PathEscape(r.Repo)+"/pipelines?"+q.Encode(), &page); err != nil {
		return nil, err
	}
	var out []Event
	for _, x := range page {
		if x.Status == "failed" && x.ID > 0 && shaRE.MatchString(x.SHA) && x.Ref == branch {
			out = append(out, Event{Kind: project.CIFailed, Forge: r.Forge, Host: r.Host, Repo: r.Repo, Branch: branch, Run: x.ID, SHA: x.SHA})
		}
	}
	return out, nil
}

func (f Forges) githubReviews(ctx context.Context, r Remote, token string) ([]Event, error) {
	var pulls []struct {
		Number int64 `json:"number"`
		Head   struct {
			Ref string `json:"ref"`
		} `json:"head"`
	}
	q := url.Values{"state": {"open"}, "per_page": {strconv.Itoa(Recent)}}
	if err := f.get(ctx, r, token, "/repos/"+r.Repo+"/pulls?"+q.Encode(), &pulls); err != nil {
		return nil, err
	}
	var out []Event
	var errs []error
	for _, p := range pulls {
		if p.Number <= 0 || !project.ValidBranch(p.Head.Ref) {
			continue
		}
		var reviews []struct {
			ID    int64  `json:"id"`
			State string `json:"state"`
		}
		if err := f.get(ctx, r, token, fmt.Sprintf("/repos/%s/pulls/%d/reviews?per_page=100", r.Repo, p.Number), &reviews); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, x := range reviews {
			if x.State == "CHANGES_REQUESTED" && x.ID > 0 {
				out = append(out, Event{Kind: project.ChangesRequested, Forge: r.Forge, Host: r.Host, Repo: r.Repo,
					Branch: p.Head.Ref, Number: p.Number, Review: x.ID})
			}
		}
	}
	return out, errors.Join(errs...)
}

func (f Forges) gitlabReviews(ctx context.Context, r Remote, token string) ([]Event, error) {
	var mrs []struct {
		IID    int64  `json:"iid"`
		Source string `json:"source_branch"`
	}
	q := url.Values{"state": {"opened"}, "per_page": {strconv.Itoa(Recent)}}
	base := "/projects/" + url.PathEscape(r.Repo) + "/merge_requests"
	if err := f.get(ctx, r, token, base+"?"+q.Encode(), &mrs); err != nil {
		return nil, err
	}
	var out []Event
	var errs []error
	for _, m := range mrs {
		if m.IID <= 0 || !project.ValidBranch(m.Source) {
			continue
		}
		var reviewers []struct {
			User struct {
				ID int64 `json:"id"`
			} `json:"user"`
			State string `json:"state"`
		}
		if err := f.get(ctx, r, token, fmt.Sprintf("%s/%d/reviewers", base, m.IID), &reviewers); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, x := range reviewers {
			if x.State == "requested_changes" && x.User.ID > 0 {
				out = append(out, Event{Kind: project.ChangesRequested, Forge: r.Forge, Host: r.Host, Repo: r.Repo,
					Branch: m.Source, Number: m.IID, Review: x.User.ID})
			}
		}
	}
	return out, errors.Join(errs...)
}
