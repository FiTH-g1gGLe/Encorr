package app

// Indexer settings: change an indexer's API key, turn it on or off and set
// daily limits in Prowlarr, from Encorr (handy from a phone). Prowlarr tests
// the indexer before saving, and Radarr/Sonarr get the change straight away.
// The key itself is never sent back to the browser, only its last 4 letters.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/FiTH-g1gGLe/encorr/internal/arr"
	"github.com/FiTH-g1gGLe/encorr/internal/store"
)

// IndexerSettings is what the indexer settings window shows.
type IndexerSettings struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Priority   int    `json:"priority"`
	HasKey     bool   `json:"hasKey"`
	KeyHint    string `json:"keyHint,omitempty"`
	KeyField   bool   `json:"keyField"` // false: this indexer signs in another way (edit it in Prowlarr)
	GrabLimit  *int   `json:"grabLimit"`
	QueryLimit *int   `json:"queryLimit"`
	Site       string `json:"site,omitempty"`
}

// IndexerChange is what the window sends back. An empty APIKey keeps the old one.
type IndexerChange struct {
	Enabled    bool   `json:"enabled"`
	APIKey     string `json:"apiKey"`
	GrabLimit  *int   `json:"grabLimit"`
	QueryLimit *int   `json:"queryLimit"`
	Priority   int    `json:"priority"`
}

func ixFields(ix map[string]any) []any { f, _ := ix["fields"].([]any); return f }

// setField changes a field's value; it reports false when the field isn't there.
func setField(ix map[string]any, name string, v any) bool {
	for _, f := range ixFields(ix) {
		if fm, ok := f.(map[string]any); ok && fm["name"] == name {
			fm["value"] = v
			return true
		}
	}
	return false
}

func intPtr(v any) *int {
	switch n := v.(type) {
	case float64:
		if n > 0 {
			i := int(n)
			return &i
		}
	case int:
		if n > 0 {
			return &n
		}
	}
	return nil
}

func indexerView(ix map[string]any) IndexerSettings {
	v := IndexerSettings{Name: strings.TrimSuffix(canon(ix["name"]), " (Prowlarr)")}
	v.ID, _ = strconv.Atoi(canon(ix["id"]))
	v.Enabled = canon(ix["enable"]) == "1"
	v.Priority, _ = strconv.Atoi(canon(ix["priority"]))
	if key, ok := fieldValue(ix, "apiKey"); ok {
		v.KeyField = true
		k := store.Secret(canon(key))
		v.HasKey, v.KeyHint = k != "", k.Masked()
	}
	if g, ok := fieldValue(ix, "baseSettings.grabLimit"); ok {
		v.GrabLimit = intPtr(g)
	}
	if q, ok := fieldValue(ix, "baseSettings.queryLimit"); ok {
		v.QueryLimit = intPtr(q)
	}
	if u, ok := fieldValue(ix, "baseUrl"); ok {
		v.Site = canon(u)
	}
	return v
}

func (a *App) indexerFor(r *http.Request) (*arr.Client, map[string]any, int, error) {
	c := a.Prowlarr()
	if c == nil {
		return nil, nil, 400, errors.New("Connect Prowlarr in Tune-up first.")
	}
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		return nil, nil, 404, errors.New("No such indexer.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var ix map[string]any
	if err := c.GetJSON(ctx, "/indexer/"+strconv.Itoa(id), &ix); err != nil {
		var ae *arr.APIError
		if errors.As(err, &ae) && ae.Status == 404 {
			return nil, nil, 404, errors.New("That indexer isn't in Prowlarr any more.")
		}
		return nil, nil, 502, err
	}
	return c, ix, 200, nil
}

// hIndexer returns one indexer's settings (never the key itself).
func (a *App) hIndexer(w http.ResponseWriter, r *http.Request, u *store.User) {
	_, ix, code, err := a.indexerFor(r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	writeJSON(w, 200, indexerView(ix))
}

// applyIndexerChange writes the change into Prowlarr's indexer object.
func applyIndexerChange(ix map[string]any, ch IndexerChange) error {
	ix["enable"] = ch.Enabled
	if ch.Priority >= 1 && ch.Priority <= 50 {
		ix["priority"] = ch.Priority
	}
	if k := strings.TrimSpace(ch.APIKey); k != "" {
		if strings.ContainsAny(k, " \t\r\n") || len(k) > 200 {
			return errors.New("That doesn't look like an API key: copy it again from the indexer's website.")
		}
		if !setField(ix, "apiKey", k) {
			return errors.New("This indexer doesn't use an API key. Change it in Prowlarr instead.")
		}
	}
	lim := func(p *int) any {
		if p == nil || *p <= 0 {
			return nil
		}
		return *p
	}
	setField(ix, "baseSettings.grabLimit", lim(ch.GrabLimit))
	setField(ix, "baseSettings.queryLimit", lim(ch.QueryLimit))
	return nil
}

// friendlyIndexerErr turns Prowlarr's test failure into plain words.
func friendlyIndexerErr(name string, err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "Prowlarr answered") {
		msg = msg[i+2:]
	}
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "api key") || strings.Contains(low, "apikey") || strings.Contains(low, "unauthorized") || strings.Contains(low, "credentials"):
		return name + " didn't accept that API key. Copy it again from your account page on " + name + "'s website, then try again."
	case strings.Contains(low, "flagged") || strings.Contains(low, "suspend") || strings.Contains(low, "disabled"):
		return name + " says this account is blocked or flagged: " + msg
	case strings.Contains(low, "limit"):
		return name + " says you've hit today's limit. Try again later: " + msg
	}
	return name + " test failed: " + msg
}

// hTestIndexer tries the change without saving it.
func (a *App) hTestIndexer(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, ix, code, err := a.indexerFor(r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	var ch IndexerChange
	if err := readJSON(r, &ch); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	ch.Enabled = true
	if err := applyIndexerChange(ix, ch); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := c.PostJSON(ctx, "/indexer/test", ix, nil); err != nil {
		writeErr(w, 400, friendlyIndexerErr(indexerView(ix).Name, err))
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// hSaveIndexer saves the change. Turning an indexer on runs Prowlarr's test
// first and refuses to save if it fails; then Radarr and Sonarr are updated.
func (a *App) hSaveIndexer(w http.ResponseWriter, r *http.Request, u *store.User) {
	c, ix, code, err := a.indexerFor(r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	var ch IndexerChange
	if err := readJSON(r, &ch); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	before := indexerView(ix)
	if err := applyIndexerChange(ix, ch); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	path := "/indexer/" + strconv.Itoa(before.ID)
	if !ch.Enabled {
		path += "?forceSave=true" // nothing to test when it's being turned off
	}
	if err := c.PutJSON(ctx, path, ix); err != nil {
		writeErr(w, 400, friendlyIndexerErr(before.Name, err))
		return
	}
	_ = c.PostJSON(ctx, "/command", map[string]any{"name": "ApplicationIndexerSync", "forceSync": true}, nil)

	var did []string
	if strings.TrimSpace(ch.APIKey) != "" {
		did = append(did, "new API key")
	}
	if ch.Enabled != before.Enabled {
		did = append(did, map[bool]string{true: "turned on", false: "turned off"}[ch.Enabled])
	}
	if len(did) == 0 {
		did = append(did, "settings changed")
	}
	a.logf("%s (indexer): %s by %s", before.Name, strings.Join(did, ", "), u.Username)
	var after map[string]any
	if c.GetJSON(ctx, "/indexer/"+strconv.Itoa(before.ID), &after) == nil {
		writeJSON(w, 200, indexerView(after))
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
