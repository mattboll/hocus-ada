package slack

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// API is Slack's Web API.
const API = "https://slack.com/api/"

type apiError struct{ method, err string }

func (e apiError) Error() string { return e.method + ": " + e.err }

// call makes a Web API call, form-encoded; lists and maps as JSON. It waits when Slack says so.
func call(client *http.Client, base, token, method string, params map[string]any) (map[string]any, error) {
	form := url.Values{}
	for k, v := range params {
		switch x := v.(type) {
		case nil:
		case string:
			form.Set(k, x)
		case bool:
			form.Set(k, strconv.FormatBool(x))
		case int:
			form.Set(k, strconv.Itoa(x))
		default:
			b, _ := json.Marshal(x)
			form.Set(k, string(b))
		}
	}
	for attempt := 0; attempt < 5; attempt++ {
		req, err := http.NewRequest("POST", base+method, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			time.Sleep(time.Duration(max(wait, 1)) * time.Second)
			continue
		}
		if err != nil || resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", method, resp.StatusCode)
		}
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		if ok, _ := out["ok"].(bool); !ok {
			e, _ := out["error"].(string)
			return nil, apiError{method, e}
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: rate limited", method)
}

func download(client *http.Client, token, rawURL, dest string) error {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 512<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Small accessors for Slack's JSON.
func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func obj(m map[string]any, k string) map[string]any { o, _ := m[k].(map[string]any); return o }

func list(m map[string]any, k string) []map[string]any {
	var out []map[string]any
	if a, ok := m[k].([]any); ok {
		for _, x := range a {
			if o, ok := x.(map[string]any); ok {
				out = append(out, o)
			}
		}
	}
	return out
}
