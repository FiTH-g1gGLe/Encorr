package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestBrowseLanguageAndAnime(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_ = json.NewEncoder(w).Encode(map[string]any{"page": 1, "total_pages": 1, "results": []any{
			map[string]any{"id": 1, "name": "Some Show", "original_language": "en", "genre_ids": []int{18}},
			map[string]any{"id": 2, "name": "Some Anime", "original_language": "ja", "genre_ids": []int{16}},
		}})
	}))
	defer srv.Close()
	old := BaseURL
	BaseURL = srv.URL
	defer func() { BaseURL = old }()
	c := New("k", "en-GB", "GB")

	if _, _, err := c.Browse(context.Background(), "tv", Filter{Language: "en"}, 1); err != nil {
		t.Fatal(err)
	}
	if got.Get("with_original_language") != "en" || got.Get("without_keywords") != animeKeyword {
		t.Fatalf("English, no anime by default: %v", got)
	}
	if _, _, err := c.Browse(context.Background(), "tv", Filter{Anime: true, Genres: []int{16}}, 1); err != nil {
		t.Fatal(err)
	}
	if got.Get("with_original_language") != "" || got.Get("without_keywords") != "" {
		t.Fatalf("any language, anime included: %v", got)
	}
	c.Browse(context.Background(), "movie", Filter{Genres: []int{80, 9648}}, 1)
	if got.Get("with_genres") != "80,9648" {
		t.Fatalf("crime and mystery: %v", got.Get("with_genres"))
	}
	c.Browse(context.Background(), "movie", Filter{Genres: []int{80, 9648}, GenreAny: true}, 1)
	if got.Get("with_genres") != "80|9648" {
		t.Fatalf("crime or mystery: %v", got.Get("with_genres"))
	}
	if !matches(Result{GenreIDs: []int{80, 9648, 18}}, "movie", Filter{Genres: []int{80, 9648}}) ||
		matches(Result{GenreIDs: []int{80}}, "movie", Filter{Genres: []int{80, 9648}}) ||
		!matches(Result{GenreIDs: []int{80}}, "movie", Filter{Genres: []int{80, 9648}, GenreAny: true}) {
		t.Fatal("all / any of the genres")
	}
	// Search can't filter, so results are checked here.
	cards, _, err := c.Browse(context.Background(), "tv", Filter{Query: "some", Anime: true}, 1)
	if err != nil || len(cards) != 2 {
		t.Fatalf("no language or anime limits: %v %v", cards, err)
	}
	cards, _, _ = c.Browse(context.Background(), "tv", Filter{Query: "some2", Language: "en"}, 1)
	if len(cards) != 1 || cards[0].Title != "Some Show" {
		t.Fatalf("English only, anime left out: %v", cards)
	}
}
