package app

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/FiTH-g1gGLe/encorr/internal/arr"
	"github.com/FiTH-g1gGLe/encorr/internal/store"
)

func TestNotOut(t *testing.T) {
	cases := []struct {
		m    arr.MovieInfo
		want bool
	}{
		{arr.MovieInfo{Status: "inCinemas", IsAvailable: true}, true}, // Radarr says "available" from the cinema date: still not out at home
		{arr.MovieInfo{Status: "announced"}, true},
		{arr.MovieInfo{Status: "released"}, false},
		{arr.MovieInfo{Status: "inCinemas", HasFile: true}, false},
		{arr.MovieInfo{}, false},
	}
	for _, c := range cases {
		if got := c.m.NotOut(); got != c.want {
			t.Fatalf("%+v: %v", c.m, got)
		}
	}
}

func TestWaitForHomeRelease(t *testing.T) {
	movies := map[string]map[string]any{
		"/api/v3/movie/7": {"id": 7, "title": "Avengers: Doomsday", "minimumAvailability": "announced", "status": "announced"},
		"/api/v3/movie/8": {"id": 8, "title": "Out Already", "minimumAvailability": "announced", "status": "released"},
	}
	puts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := movies[r.URL.Path]
		if r.Method == http.MethodPut {
			puts++
			_ = json.NewDecoder(r.Body).Decode(&m)
			movies[r.URL.Path] = m
		}
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := New(st, log.New(io.Discard, "", 0))
	_ = st.Update(func(d *store.Data) error {
		for i, ext := range []int{7, 8} {
			d.Media = append(d.Media, &store.Media{ID: i + 1, Type: store.TypeMovie, ExternalID: ext})
			d.Requests = append(d.Requests, &store.Request{ID: i + 1, MediaID: i + 1, Status: store.ReqApproved})
		}
		return nil
	})
	c := &arr.Client{Name: "Radarr", URL: srv.URL, APIKey: "k"}
	info := map[int]arr.MovieInfo{
		7: {ID: 7, Status: "announced", MinimumAvailability: "announced"},
		8: {ID: 8, Status: "released", MinimumAvailability: "announced"},
	}
	if msg := a.waitForHomeRelease(context.Background(), c, info); msg == "" {
		t.Fatal("the unreleased film should be switched")
	}
	if puts != 1 || movies["/api/v3/movie/7"]["minimumAvailability"] != "released" || movies["/api/v3/movie/8"]["minimumAvailability"] != "announced" {
		t.Fatalf("only the film not out yet waits for its home release: puts=%d %v", puts, movies)
	}
	info[7] = arr.MovieInfo{ID: 7, Status: "announced", MinimumAvailability: "released"}
	if msg := a.waitForHomeRelease(context.Background(), c, info); msg != "" || puts != 1 {
		t.Fatal("already waiting: nothing to do")
	}
}
