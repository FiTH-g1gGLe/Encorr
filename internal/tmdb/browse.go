package tmdb

// Browse: the Films and TV tabs. Everything of one type, with filters
// (genre, year or decade, actor, TV channel) and a sort order, or a search
// limited to that type.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Filter is what the Films/TV tab asks for. Zero values mean "any".
type Filter struct {
	Query    string
	Genres   []int // all of these (or any of them, with GenreAny)
	GenreAny bool
	YearFrom int
	YearTo   int
	Person   int
	Network  int    // TV only
	Sort     string // popular (default) | top | new | az
	Language string // original language, e.g. "en"; "" for any
	Anime    bool   // include anime (off: left out)
}

// animeKeyword is TMDB's "anime" keyword.
const animeKeyword = "210024"

// isAnime spots anime where keywords aren't available (search results,
// someone's credits): Japanese-language animation.
func isAnime(r Result) bool { return r.Language == "ja" && hasGenre(r, 16) }

type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Genres lists TMDB's genres for films or TV.
func (c *Client) Genres(ctx context.Context, typ string) ([]Genre, error) {
	if typ != "movie" && typ != "tv" {
		return nil, errors.New("unknown type")
	}
	var v struct {
		Genres []Genre `json:"genres"`
	}
	if err := c.get(ctx, "/genre/"+typ+"/list", nil, 24*time.Hour, &v); err != nil {
		return nil, err
	}
	return v.Genres, nil
}

// PersonHit is an actor (or anyone) found by name.
type PersonHit struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Profile    string `json:"profile,omitempty"`
	Department string `json:"department,omitempty"`
}

// SearchPeople finds people by name, actors first.
func (c *Client) SearchPeople(ctx context.Context, query string) ([]PersonHit, error) {
	var p struct {
		Results []struct {
			ID          int     `json:"id"`
			Name        string  `json:"name"`
			ProfilePath string  `json:"profile_path"`
			Department  string  `json:"known_for_department"`
			Adult       bool    `json:"adult"`
			Popularity  float64 `json:"popularity"`
		} `json:"results"`
	}
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	if err := c.get(ctx, "/search/person", q, 10*time.Minute, &p); err != nil {
		return nil, err
	}
	out := []PersonHit{}
	for _, r := range p.Results {
		if r.Adult {
			continue
		}
		out = append(out, PersonHit{ID: r.ID, Name: r.Name, Profile: r.ProfilePath, Department: r.Department})
		if len(out) == 8 {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Department == "Acting" && out[j].Department != "Acting" })
	return out, nil
}

// Browse returns one page of films or shows matching the filter.
func (c *Client) Browse(ctx context.Context, typ string, f Filter, page int) ([]Card, int, error) {
	if typ != "movie" && typ != "tv" {
		return nil, 0, errors.New("unknown type")
	}
	page = max(page, 1)
	if strings.TrimSpace(f.Query) != "" {
		return c.browseSearch(ctx, typ, f, page)
	}
	if f.Person > 0 && typ == "tv" {
		return c.browsePersonTV(ctx, f, page) // TV discover can't filter by actor
	}
	q := url.Values{"include_adult": {"false"}, "page": {strconv.Itoa(page)}}
	date := "primary_release_date"
	if typ == "tv" {
		date = "first_air_date"
	}
	switch f.Sort {
	case "top":
		q.Set("sort_by", "vote_average.desc")
		q.Set("vote_count.gte", map[string]string{"movie": "300", "tv": "150"}[typ])
	case "new":
		q.Set("sort_by", date+".desc")
		q.Set(date+".lte", time.Now().Format("2006-01-02"))
		q.Set("vote_count.gte", "5")
	case "az":
		q.Set("sort_by", map[string]string{"movie": "title.asc", "tv": "name.asc"}[typ])
		q.Set("vote_count.gte", "50")
	default:
		q.Set("sort_by", "popularity.desc")
	}
	if len(f.Genres) > 0 {
		ids := make([]string, len(f.Genres))
		for i, g := range f.Genres {
			ids[i] = strconv.Itoa(g)
		}
		sep := "," // TMDB: comma = all of them, pipe = any of them
		if f.GenreAny {
			sep = "|"
		}
		q.Set("with_genres", strings.Join(ids, sep))
	}
	if f.YearFrom > 0 {
		q.Set(date+".gte", fmt.Sprintf("%d-01-01", f.YearFrom))
	}
	if f.YearTo > 0 {
		q.Set(date+".lte", minDate(q.Get(date+".lte"), fmt.Sprintf("%d-12-31", f.YearTo)))
	}
	if f.Person > 0 {
		q.Set("with_cast", strconv.Itoa(f.Person))
		q.Del("vote_count.gte")
	}
	if f.Network > 0 && typ == "tv" {
		q.Set("with_networks", strconv.Itoa(f.Network))
	}
	if f.Language != "" {
		q.Set("with_original_language", f.Language)
	}
	if !f.Anime {
		q.Set("without_keywords", animeKeyword)
	}
	var p Page
	if err := c.get(ctx, "/discover/"+typ, q, 30*time.Minute, &p); err != nil {
		return nil, 0, err
	}
	return cards(p, typ), min(p.TotalPages, 500), nil
}

func minDate(a, b string) string {
	if a != "" && a < b {
		return a
	}
	return b
}

// browseSearch searches by name within one type. TMDB's search can't
// filter, so genre and years are applied to each page of results.
func (c *Client) browseSearch(ctx context.Context, typ string, f Filter, page int) ([]Card, int, error) {
	q := url.Values{"query": {strings.TrimSpace(f.Query)}, "page": {strconv.Itoa(page)}, "include_adult": {"false"}}
	var p Page
	if err := c.get(ctx, "/search/"+typ, q, 10*time.Minute, &p); err != nil {
		return nil, 0, err
	}
	keep := p.Results[:0]
	for _, r := range p.Results {
		if matches(r, typ, f) {
			keep = append(keep, r)
		}
	}
	p.Results = keep
	return cards(p, typ), min(p.TotalPages, 500), nil
}

func matches(r Result, typ string, f Filter) bool {
	if f.Language != "" && r.Language != "" && r.Language != f.Language {
		return false
	}
	if !f.Anime && isAnime(r) {
		return false
	}
	if len(f.Genres) > 0 {
		hits := 0
		for _, g := range f.Genres {
			if hasGenre(r, g) {
				hits++
			}
		}
		if hits == 0 || (!f.GenreAny && hits < len(f.Genres)) {
			return false
		}
	}
	date := r.ReleaseDate
	if typ == "tv" {
		date = r.FirstAirDate
	}
	y := YearOf(date)
	if (f.YearFrom > 0 || f.YearTo > 0) && y == 0 {
		return false
	}
	return (f.YearFrom == 0 || y >= f.YearFrom) && (f.YearTo == 0 || y <= f.YearTo)
}

// browsePersonTV lists the shows someone was in, filtered and sorted here.
func (c *Client) browsePersonTV(ctx context.Context, f Filter, page int) ([]Card, int, error) {
	var v struct {
		Cast []Result `json:"cast"`
	}
	if err := c.get(ctx, "/person/"+strconv.Itoa(f.Person)+"/tv_credits", nil, time.Hour, &v); err != nil {
		return nil, 0, err
	}
	seen := map[int]bool{}
	var list []Result
	for _, r := range v.Cast {
		// Skip chat shows and award nights, where actors appear as themselves.
		if seen[r.ID] || !matches(r, "tv", f) || hasGenre(r, 10767) || hasGenre(r, 10763) {
			continue
		}
		seen[r.ID] = true
		list = append(list, r)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		switch f.Sort {
		case "top":
			return a.VoteAverage > b.VoteAverage
		case "new":
			return a.FirstAirDate > b.FirstAirDate
		case "az":
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.Popularity > b.Popularity
	})
	const per = 20
	pages := max(1, (len(list)+per-1)/per)
	from := (page - 1) * per
	if from >= len(list) {
		return []Card{}, pages, nil
	}
	return cards(Page{Results: list[from:min(from+per, len(list))]}, "tv"), pages, nil
}

func hasGenre(r Result, g int) bool {
	for _, x := range r.GenreIDs {
		if x == g {
			return true
		}
	}
	return false
}
