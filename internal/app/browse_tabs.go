package app

// The Films and TV tabs: everything of one type, searchable and filterable.

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/FiTH-g1gGLe/encorr/internal/store"
	"github.com/FiTH-g1gGLe/encorr/internal/tmdb"
)

// tvChannels are the channels and streaming services offered as a TV filter
// (TMDB network ids).
var tvChannels = []map[string]any{
	{"id": 213, "name": "Netflix"}, {"id": 1024, "name": "Prime Video"}, {"id": 2739, "name": "Disney+"},
	{"id": 2552, "name": "Apple TV+"}, {"id": 49, "name": "HBO"}, {"id": 3186, "name": "HBO Max"},
	{"id": 4330, "name": "Paramount+"}, {"id": 453, "name": "Hulu"}, {"id": 1063, "name": "Sky Atlantic"},
	{"id": 4, "name": "BBC One"}, {"id": 332, "name": "BBC Two"}, {"id": 3, "name": "BBC iPlayer"},
	{"id": 9, "name": "ITV1"}, {"id": 26, "name": "Channel 4"}, {"id": 99, "name": "Channel 5"},
	{"id": 174, "name": "AMC"}, {"id": 88, "name": "FX"}, {"id": 67, "name": "Showtime"},
	{"id": 318, "name": "Starz"}, {"id": 6, "name": "NBC"}, {"id": 2, "name": "ABC"}, {"id": 16, "name": "CBS"},
	{"id": 19, "name": "FOX"}, {"id": 64, "name": "Discovery"}, {"id": 1, "name": "Fuji TV"}, {"id": 98, "name": "Crunchyroll"},
}

// browseLanguages are the original languages offered as a filter.
var browseLanguages = []map[string]string{
	{"code": "en", "name": "English"}, {"code": "es", "name": "Spanish"}, {"code": "fr", "name": "French"},
	{"code": "de", "name": "German"}, {"code": "it", "name": "Italian"}, {"code": "ja", "name": "Japanese"},
	{"code": "ko", "name": "Korean"}, {"code": "zh", "name": "Chinese"}, {"code": "hi", "name": "Hindi"},
	{"code": "da", "name": "Danish"}, {"code": "sv", "name": "Swedish"}, {"code": "no", "name": "Norwegian"},
	{"code": "nl", "name": "Dutch"}, {"code": "pt", "name": "Portuguese"}, {"code": "tr", "name": "Turkish"},
	{"code": "pl", "name": "Polish"}, {"code": "th", "name": "Thai"},
}

func browseType(r *http.Request) string {
	if t := r.PathValue("type"); t == "movie" || t == "tv" {
		return t
	}
	return ""
}

// hBrowse is one page of a Films/TV tab.
func (a *App) hBrowse(w http.ResponseWriter, r *http.Request, u *store.User) {
	typ := browseType(r)
	if typ == "" {
		writeErr(w, 404, "Films or TV only.")
		return
	}
	q := r.URL.Query()
	n := func(k string) int { v, _ := strconv.Atoi(q.Get(k)); return max(v, 0) }
	f := tmdb.Filter{Query: strings.TrimSpace(q.Get("q")), GenreAny: q.Get("gmode") == "any", YearFrom: n("from"), YearTo: n("to"),
		Person: n("person"), Network: n("network"), Sort: q.Get("sort"), Anime: q.Get("anime") == "1"}
	for _, g := range strings.Split(q.Get("genre"), ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(g)); err == nil && id > 0 && len(f.Genres) < 6 {
			f.Genres = append(f.Genres, id)
		}
	}
	// Language: English unless asked otherwise ("any" for every language).
	switch l := strings.ToLower(q.Get("lang")); {
	case l == "any":
	case len(l) == 2 && l[0] >= 'a' && l[0] <= 'z' && l[1] >= 'a' && l[1] <= 'z':
		f.Language = l
	default:
		f.Language = "en"
	}
	if len(f.Query) > 100 {
		f.Query = f.Query[:100]
	}
	cards, pages, err := a.TMDB().Browse(r.Context(), typ, f, n("page"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"results": a.annotate(cards, u.ID), "totalPages": pages})
}

// hBrowseOptions lists what the filters can be set to.
func (a *App) hBrowseOptions(w http.ResponseWriter, r *http.Request, u *store.User) {
	typ := browseType(r)
	if typ == "" {
		writeErr(w, 404, "Films or TV only.")
		return
	}
	genres, err := a.TMDB().Genres(r.Context(), typ)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"genres": genres, "languages": browseLanguages}
	if typ == "tv" {
		out["channels"] = tvChannels
	}
	writeJSON(w, 200, out)
}

// hFindActor looks people up by name for the actor filter.
func (a *App) hFindActor(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		writeJSON(w, 200, map[string]any{"results": []any{}})
		return
	}
	hits, err := a.TMDB().SearchPeople(r.Context(), q)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"results": hits})
}
