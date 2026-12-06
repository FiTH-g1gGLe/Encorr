package app

// Wrong-copy check: a fake or mislabelled download (a cartoon, a trailer, a
// different film) usually gives itself away by its length. Once an hour,
// films that arrived in the last two weeks are compared with how long the
// film really is; one far too short is reported as a problem, so the owner
// can replace it with one tap (Requests → Problems, or "Fix this copy").

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/FiTH-g1gGLe/encorr/internal/notify"
	"github.com/FiTH-g1gGLe/encorr/internal/store"
)

const wrongCopyNote = "Encorr's check: "

// parseRunTime reads Radarr's "1:58:03" (or "58:03") as minutes.
func parseRunTime(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	var secs float64
	for _, p := range parts {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0
		}
		secs = secs*60 + n
	}
	return secs / 60
}

// looksTooShort reports whether a file is clearly not the whole film.
func looksTooShort(fileMin, filmMin float64) bool {
	return filmMin >= 45 && fileMin > 0 && fileMin < filmMin*0.6
}

func fmtMinutes(m float64) string {
	h, mm := int(m)/60, int(m)%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", mm)
	case mm == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %02dm", h, mm)
}

func (a *App) jobWrongCopies(ctx context.Context) (string, error) {
	c := a.Radarr()
	if c == nil {
		return "Radarr isn't connected", nil
	}
	var movies []struct {
		Title     string `json:"title"`
		Year      int    `json:"year"`
		TMDBID    int    `json:"tmdbId"`
		Runtime   int    `json:"runtime"`
		MovieFile *struct {
			DateAdded time.Time `json:"dateAdded"`
			MediaInfo struct {
				RunTime string `json:"runTime"`
			} `json:"mediaInfo"`
		} `json:"movieFile"`
	}
	if err := c.GetJSON(ctx, "/movie", &movies); err != nil {
		return "", err
	}
	var found []*store.Issue
	for _, m := range movies {
		f := m.MovieFile
		if f == nil || time.Since(f.DateAdded) > 14*24*time.Hour {
			continue
		}
		fileMin := parseRunTime(f.MediaInfo.RunTime)
		if !looksTooShort(fileMin, float64(m.Runtime)) {
			continue
		}
		note := fmt.Sprintf("%sthe file is %s long, but the film is about %s. It's probably the wrong video.", wrongCopyNote, fmtMinutes(fileMin), fmtMinutes(float64(m.Runtime)))
		var is *store.Issue
		_ = a.Store.Update(func(d *store.Data) error {
			e, ok := d.Library[store.LibKey(store.TypeMovie, m.TMDBID)]
			if !ok || e.Empty() {
				return nil // not in the library yet
			}
			for _, x := range d.Issues {
				// Already reported (or replaced) since this file arrived.
				if x.Type == store.TypeMovie && x.TMDBID == m.TMDBID && x.Created.After(f.DateAdded) {
					return nil
				}
			}
			owner := 0
			for _, u := range d.Users {
				if u.Role == store.RoleAdmin {
					owner = u.ID
					break
				}
			}
			is = &store.Issue{ID: d.NewID("issue"), Type: store.TypeMovie, TMDBID: m.TMDBID, Title: m.Title, Year: m.Year,
				Kind: "wrong", Note: note, Status: store.IssueOpen, ReportedBy: owner, Created: time.Now()}
			if med := d.MediaByTMDB(store.TypeMovie, m.TMDBID); med != nil {
				is.Poster = med.Poster
			}
			is.Log("reported", "Wrong film or episode (found by Encorr's length check)")
			d.Issues = append(d.Issues, is)
			return nil
		})
		if is != nil {
			found = append(found, is)
		}
	}
	for _, is := range found {
		a.activity("warn", "Looks like the wrong video: "+issueLabel(is), strings.TrimPrefix(is.Note, wrongCopyNote))
		a.Notify(notify.Message{Event: notify.EventReported, Title: issueLabel(is), Year: is.Year, Poster: ImageURL(is.Poster, "w342"),
			Detail: strings.TrimPrefix(is.Note, wrongCopyNote) + " Replace it in Encorr → Requests → Problems."})
	}
	if len(found) == 0 {
		return "Nothing looks wrong", nil
	}
	return fmt.Sprintf("%d %s look wrong", len(found), plural(len(found), "film", "films")), nil
}
