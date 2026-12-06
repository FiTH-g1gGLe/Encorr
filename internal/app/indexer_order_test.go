package app

import (
	"strings"
	"testing"
)

func ixObj(id int, name string, prio int) map[string]any {
	return map[string]any{"id": float64(id), "name": name, "enable": true, "protocol": "usenet", "priority": float64(prio)}
}

func TestPlanIndexerOrder(t *testing.T) {
	idx := []map[string]any{ixObj(1, "Geek", 10), ixObj(2, "Su", 20), ixObj(3, "Ninja", 30), ixObj(4, "Tiny", 25)}
	stats := []reportIndexer{
		{Name: "Geek", Grabs90: 100, Failed90: 40, Missing90: 38}, // 98% once missing pieces are excused
		{Name: "Su", Grabs90: 100, Failed90: 20, Missing90: 2},    // 82%
		{Name: "Ninja", Grabs90: 50, Failed90: 0},                 // 100%
		{Name: "Tiny", Grabs90: 5, Failed90: 5},                   // too few to judge
	}
	// Suggest (5 points): Ninja beats Su by 18, but Geek only by 2, so Geek keeps first.
	p := planIndexerOrder(idx, stats, orderGapSuggest)
	if p == nil {
		t.Fatal("expected a new order")
	}
	if got := p.names(p.Proposed); got != "Geek, Ninja, Su" {
		t.Fatalf("order: %s", got)
	}
	if p.NewPrio[3] != 20 || p.NewPrio[2] != 30 || len(p.NewPrio) != 2 {
		t.Fatalf("priorities reuse the existing numbers: %v", p.NewPrio)
	}
	if _, moved := p.NewPrio[4]; moved {
		t.Fatal("an indexer with too few downloads keeps its priority")
	}
	if !strings.Contains(p.why(), "Ninja 100% (50 downloads)") {
		t.Fatal(p.why())
	}
	// Close results keep your order.
	stats[1].Failed90 = 4 // Su 98%
	if p := planIndexerOrder(idx, stats, orderGapAuto); p != nil {
		t.Fatalf("2 points isn't clearly ahead: %s", p.names(p.Proposed))
	}
	// Already in the best order: nothing to do.
	idx2 := []map[string]any{ixObj(3, "Ninja", 10), ixObj(1, "Geek", 20)}
	if p := planIndexerOrder(idx2, stats, orderGapSuggest); p != nil {
		t.Fatal("already fine")
	}
	// Same priority everywhere: numbers are spread so the order sticks.
	idx3 := []map[string]any{ixObj(2, "Su", 25), ixObj(3, "Ninja", 25)}
	stats[2].Failed90 = 30 // Ninja 40%, Su 96%: Su should go ahead of Ninja (first by name)
	p = planIndexerOrder(idx3, stats, orderGapSuggest)
	if p == nil || p.NewPrio[3] != 26 || len(p.NewPrio) != 1 {
		t.Fatalf("ties: %+v", p)
	}
	// Turned-off indexers are left alone.
	idx3[1]["enable"] = false
	if p := planIndexerOrder(idx3, stats, orderGapSuggest); p != nil {
		t.Fatal("one judged indexer: nothing to order")
	}
}
