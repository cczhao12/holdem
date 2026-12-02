package engine

import (
	"math/rand"
	"testing"
)

func TestEquitySanity(t *testing.T) {
	ps := make([]*Player, MaxSeats)
	for i := range ps {
		ps[i] = &Player{Seat: i, Chips: 1000, Status: Active, Bot: true}
	}
	ps[0].Hole = [2]Card{ParseCard("7c"), ParseCard("2d")}
	g := &Game{Players: ps, rnd: rand.New(rand.NewSource(7))}
	g.Board = cards("AhKd9s")

	eq := g.equity(0, 800)
	if eq > 0.20 {
		t.Fatalf("7-2 在 A K 9 面上对 5 家，胜率不可能有 %.2f", eq)
	}
	t.Logf("7-2 胜率 %.3f", eq)

	ps[0].Hole = [2]Card{ParseCard("Ad"), ParseCard("Ah")}
	g2 := &Game{Players: ps, rnd: rand.New(rand.NewSource(7))}
	g2.Board = cards("As7d2c")
	eq2 := g2.equity(0, 800)
	if eq2 < 0.55 {
		t.Fatalf("三条 A 对 5 家胜率不应只有 %.2f", eq2)
	}
	t.Logf("三条 A 胜率 %.3f", eq2)
}
