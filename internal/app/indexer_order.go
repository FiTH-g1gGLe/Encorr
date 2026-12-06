package app

// Indexer order: put the indexers whose downloads actually work first.
// Prowlarr's priority only breaks ties (the same release on two indexers),
// so this is a gentle nudge, judged on 90 days of Radarr/Sonarr history.
// Downloads that failed because the news servers were missing pieces don't
// count against an indexer: that's not its fault.
//
// Tune-up suggests it (5-point gap is enough to mention); Autopilot, when
// switched on, applies it once a day but only for a clear gap (10 points).

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FiTH-g1gGLe/encorr/internal/store"
)

const (
	orderMinGrabs   = 20 // downloads needed before an indexer is judged
	orderGapSuggest = 5  // percentage points: Tune-up mentions it
	orderGapAuto    = 10 // percentage points: Autopilot acts on it
)

// ixStatsCache keeps the (slow) 90-day history numbers for a few minutes.
var ixStatsCache struct {
	sync.Mutex
	at    time.Time
	stats []reportIndexer
}

func (a *App) indexerStats(ctx context.Context) []reportIndexer {
	ixStatsCache.Lock()
	defer ixStatsCache.Unlock()
	if ixStatsCache.stats != nil && time.Since(ixStatsCache.at) < 10*time.Minute {
		return ixStatsCache.stats
	}
	if a.Prowlarr() == nil {
		return nil
	}
	ixStatsCache.stats, ixStatsCache.at = a.reportIndexers(ctx), time.Now()
	return ixStatsCache.stats
}

func forgetIndexerStats() {
	ixStatsCache.Lock()
	ixStatsCache.stats = nil
	ixStatsCache.Unlock()
}

type rankedIx struct {
	ID       int
	Name     string
	Priority int
	Grabs    int
	Bad      int
	Rate     float64 // % of downloads that worked (missing pieces excluded)
}

// orderPlan is a proposed re-ordering.
type orderPlan struct {
	Current, Proposed []rankedIx
	NewPrio           map[int]int // indexer id -> new priority
	OldPrio           map[int]int
}

func (p *orderPlan) names(list []rankedIx) string {
	var n []string
	for _, r := range list {
		n = append(n, r.Name)
	}
	return strings.Join(n, ", ")
}

func (p *orderPlan) why() string {
	var parts []string
	for _, r := range p.Proposed {
		parts = append(parts, fmt.Sprintf("%s %.0f%% (%d downloads)", r.Name, r.Rate, r.Grabs))
	}
	return "How many downloads worked in the last 90 days, not counting pieces missing on your news servers: " + strings.Join(parts, ", ") +
		". Order only matters when the same release is on more than one indexer, so the one that works best should be tried first."
}

// planIndexerOrder works out a better order, or nil when the current one is
// fine. Indexers with too few downloads keep their place and priority.
func planIndexerOrder(idx []map[string]any, stats []reportIndexer, gap float64) *orderPlan {
	byName := map[string]reportIndexer{}
	for _, s := range stats {
		byName[strings.ToLower(s.Name)] = s
	}
	var ranked []rankedIx
	for _, ix := range idx {
		if canon(ix["enable"]) != "1" || canon(ix["protocol"]) == "torrent" {
			continue
		}
		name := canon(ix["name"])
		s, ok := byName[strings.ToLower(name)]
		if !ok || s.Grabs90 < orderMinGrabs {
			continue
		}
		bad := s.Failed90 - s.Missing90
		if bad < 0 {
			bad = 0
		}
		r := rankedIx{Name: name, Priority: int(num(ix["priority"])), Grabs: s.Grabs90, Bad: bad}
		r.ID, _ = strconv.Atoi(canon(ix["id"]))
		r.Rate = math.Round(float64(s.Grabs90-bad)/float64(s.Grabs90)*1000) / 10
		ranked = append(ranked, r)
	}
	if len(ranked) < 2 {
		return nil
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Priority != ranked[j].Priority {
			return ranked[i].Priority < ranked[j].Priority
		}
		return ranked[i].Name < ranked[j].Name
	})
	cur := append([]rankedIx(nil), ranked...)
	// Move an indexer ahead of the ones before it only when it beats them by
	// the gap: close results keep the order you chose.
	prop := append([]rankedIx(nil), ranked...)
	for i := 1; i < len(prop); i++ {
		for j := i; j > 0 && prop[j].Rate-prop[j-1].Rate >= gap; j-- {
			prop[j], prop[j-1] = prop[j-1], prop[j]
		}
	}
	same := true
	for i := range cur {
		if cur[i].ID != prop[i].ID {
			same = false
		}
	}
	if same {
		return nil
	}
	// Reuse the priority numbers already in use, in order, so indexers that
	// weren't judged keep their place between them.
	slots := make([]int, len(cur))
	for i, r := range cur {
		slots[i] = r.Priority
		if i > 0 && slots[i] <= slots[i-1] {
			slots[i] = slots[i-1] + 1
		}
	}
	if slots[len(slots)-1] > 50 {
		for i := range slots {
			slots[i] = 10 + i*5
		}
	}
	p := &orderPlan{Current: cur, Proposed: prop, NewPrio: map[int]int{}, OldPrio: map[int]int{}}
	for i, r := range prop {
		p.OldPrio[r.ID] = r.Priority
		if slots[i] != r.Priority {
			p.NewPrio[r.ID] = slots[i]
		}
	}
	return p
}

// checkIndexerOrder is the Tune-up card.
func checkIndexerOrder(e *tuneEnv) []TuneFinding {
	if e.prowlarr == nil || e.prowlarr.stats == nil {
		return nil
	}
	p := planIndexerOrder(e.prowlarr.indexes, e.prowlarr.stats, orderGapSuggest)
	if p == nil {
		return nil
	}
	return []TuneFinding{{Status: "change", Current: p.names(p.Current), Recommended: p.names(p.Proposed), Why: p.why()}}
}

// setIndexerPriorities writes priorities into Prowlarr and syncs Radarr/Sonarr.
func (a *App) setIndexerPriorities(ctx context.Context, prio map[int]int) error {
	c := a.Prowlarr()
	if c == nil {
		return errors.New("Prowlarr isn't connected.")
	}
	for id, pr := range prio {
		var ix map[string]any
		if err := c.GetJSON(ctx, "/indexer/"+strconv.Itoa(id), &ix); err != nil {
			return err
		}
		ix["priority"] = pr
		if err := c.PutJSON(ctx, "/indexer/"+strconv.Itoa(id)+"?forceSave=true", ix); err != nil {
			return err
		}
	}
	_ = c.PostJSON(ctx, "/command", map[string]any{"name": "ApplicationIndexerSync", "forceSync": true}, nil)
	return nil
}

func undoData(old map[int]int) map[string]any {
	m := map[string]any{}
	for id, p := range old {
		m[strconv.Itoa(id)] = p
	}
	return map[string]any{"priorities": m}
}

// applyIndexerOrder is the Tune-up Apply (gap = the suggestion threshold).
func applyIndexerOrder(ctx context.Context, a *App, e *tuneEnv) (map[string]any, string, error) {
	if e.prowlarr == nil {
		return nil, "", userErr("Prowlarr isn't connected.")
	}
	p := planIndexerOrder(e.prowlarr.indexes, e.prowlarr.stats, orderGapSuggest)
	if p == nil {
		return nil, "", userErr("Nothing to change: the order is already fine.")
	}
	if err := a.setIndexerPriorities(ctx, p.NewPrio); err != nil {
		return nil, "", err
	}
	return undoData(p.OldPrio), p.names(p.Proposed), nil
}

func undoIndexerOrder(ctx context.Context, a *App, data map[string]any) error {
	m, _ := data["priorities"].(map[string]any)
	prio := map[int]int{}
	for k, v := range m {
		id, _ := strconv.Atoi(k)
		prio[id] = int(num(v))
	}
	return a.setIndexerPriorities(ctx, prio)
}

// jobIndexerAutopilot keeps the order up to date by itself, when switched on.
func (a *App) jobIndexerAutopilot(ctx context.Context) (string, error) {
	if !a.settings().IndexerAutopilot {
		return "Autopilot is off", nil
	}
	c := a.Prowlarr()
	if c == nil {
		return "Prowlarr isn't connected", nil
	}
	forgetIndexerStats()
	var idx []map[string]any
	if err := c.GetJSON(ctx, "/indexer", &idx); err != nil {
		return "", err
	}
	p := planIndexerOrder(idx, a.indexerStats(ctx), orderGapAuto)
	if p == nil {
		return "Indexer order is fine", nil
	}
	if err := a.setIndexerPriorities(ctx, p.NewPrio); err != nil {
		return "", err
	}
	a.recordTune(&store.TuneChange{At: time.Now(), Rule: "prowlarr-order", App: "prowlarr", Title: "Autopilot: indexer order",
		Old: p.names(p.Current), New: p.names(p.Proposed), By: "Autopilot", Undo: undoData(p.OldPrio), CanUndo: true})
	return "Reordered: " + p.names(p.Proposed), nil
}
