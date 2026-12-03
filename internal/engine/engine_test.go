package engine

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"
)

func cards(s string) []Card {
	out := []Card{}
	for i := 0; i+1 < len(s); i += 2 {
		out = append(out, ParseCard(s[i:i+2]))
	}
	return out
}

func TestEvaluateCategories(t *testing.T) {
	cases := []struct {
		cards string
		want  int
	}{
		{"AsKsQsJsTs", CatStraightFlush},
		{"9s8s7s6s5s", CatStraightFlush},
		{"AhAdAcAs2d", CatQuads},
		{"KhKdKc2s2d", CatFullHouse},
		{"AhJh9h6h3h", CatFlush},
		{"9h8s7d6c5h", CatStraight},
		{"AhAsAdKc2h", CatTrips},
		{"AhAsKdKc2h", CatTwoPair},
		{"AhAsKdQc2h", CatPair},
		{"AhKsQdJc9h", CatHighCard},
		{"Ah2s3d4c5h", CatStraight}, // 轮子
	}
	for _, c := range cases {
		cs := cards(c.cards)
		v := Best(cs)
		if v.Cat != c.want {
			t.Fatalf("%s: got cat %d (%s), want %d", c.cards, v.Cat, HandName(v), c.want)
		}
	}
}

func TestKickerOrder(t *testing.T) {
	a := Best(cards("AhAsKdQc9h")) // 一对 A，K Q 9
	b := Best(cards("AdAcJdTh8h")) // 一对 A，J T 8
	if a.Compare(b) <= 0 {
		t.Fatalf("KQ kicker should beat JT: %v vs %v", a, b)
	}
	tie1 := Best(cards("AhAsKdQc9h2d3c"))
	tie2 := Best(cards("AdAcKhQs9s2h3h"))
	if tie1.Compare(tie2) != 0 {
		t.Fatalf("same hand should tie: %v vs %v", tie1, tie2)
	}
}

func TestHeadsUpBlindsAndOrder(t *testing.T) {
	ps := []*Player{
		{Name: "A", Seat: 0, Chips: 1000},
		{Name: "B", Seat: 1, Chips: 1000},
		{Name: "空", Seat: 2}, {Name: "空", Seat: 3}, {Name: "空", Seat: 4}, {Name: "空", Seat: 5},
	}
	g := NewGame(ps, 10)
	g.StartHand()
	if g.SBSeat != g.Dealer {
		t.Fatalf("单挑时庄家应下小盲: dealer=%d sb=%d", g.Dealer, g.SBSeat)
	}
	if g.BBSeat == g.Dealer {
		t.Fatalf("大盲不应是庄家")
	}
	if g.Acting != g.Dealer {
		t.Fatalf("单挑翻前应由庄家先行动: dealer=%d acting=%d", g.Dealer, g.Acting)
	}
}

func TestShortAllInDoesNotReopen(t *testing.T) {
	ps := []*Player{
		{Name: "A", Seat: 0, Chips: 1000, Status: Active},
		{Name: "B", Seat: 1, Chips: 150, Status: Active},
		{Name: "C", Seat: 2, Chips: 1000, Status: Active},
		{Name: "D", Seat: 3, Chips: 0, Status: Out},
		{Name: "E", Seat: 4, Chips: 0, Status: Out},
		{Name: "F", Seat: 5, Chips: 0, Status: Out},
	}
	g := &Game{Players: ps, Phase: PhaseFlop, CurrentBet: 100, LastRaise: 100, MinRaiseTo: 200, rnd: rand.New(rand.NewSource(1))}
	ps[0].Bet, ps[0].Total = 100, 100
	ps[0].Acted = true
	ps[2].Acted = true
	ps[2].Bet, ps[2].Total = 100, 100

	// B 全下 150，不足最小加注 200
	if err := g.doRaise(ps[1], 150); err != nil {
		t.Fatalf("短筹码全下应当允许: %v", err)
	}
	if g.CurrentBet != 150 {
		t.Fatalf("当前注应为 150，实际 %d", g.CurrentBet)
	}
	if !ps[0].Acted {
		t.Fatalf("不足额全下不应重开已行动玩家的行动权")
	}
	if g.MinRaiseTo != 250 {
		t.Fatalf("下一次最小加注应到 250，实际 %d", g.MinRaiseTo)
	}
}

func TestSidePots(t *testing.T) {
	ps := []*Player{
		{Name: "短", Seat: 0, Chips: 0, Status: AllIn, Total: 100},
		{Name: "中", Seat: 1, Chips: 0, Status: AllIn, Total: 300},
		{Name: "长", Seat: 2, Chips: 0, Status: AllIn, Total: 500},
		{Name: "空1", Seat: 3, Status: Out},
		{Name: "空2", Seat: 4, Status: Out},
		{Name: "空3", Seat: 5, Status: Out},
	}
	board := cards("2c7d9hJs3c")
	ps[0].Hole = [2]Card{ParseCard("As"), ParseCard("Ah")} // 一对 A
	ps[1].Hole = [2]Card{ParseCard("Ks"), ParseCard("Kh")} // 一对 K
	ps[2].Hole = [2]Card{ParseCard("Qs"), ParseCard("Qh")} // 一对 Q

	g := &Game{Players: ps, Dealer: 0, rnd: rand.New(rand.NewSource(1))}
	g.Board = board
	vals := map[int]HandValue{}
	for _, p := range ps[:3] {
		v := Best(append([]Card{p.Hole[0], p.Hole[1]}, board...))
		vals[p.Seat] = v
		p.Hand = Describe(v)
	}
	g.distribute(vals)

	if ps[0].Chips != 300 {
		t.Fatalf("主池 300 应归一对 A，实际 %d", ps[0].Chips)
	}
	if ps[1].Chips != 400 {
		t.Fatalf("边池 400 应归一对 K，实际 %d", ps[1].Chips)
	}
	if ps[2].Chips != 200 {
		t.Fatalf("最高层未被跟注的 200 应退回，实际 %d", ps[2].Chips)
	}
	if ps[0].Chips+ps[1].Chips+ps[2].Chips != 900 {
		t.Fatalf("筹码不应丢失: %d", ps[0].Chips+ps[1].Chips+ps[2].Chips)
	}
}

// TestBotGameChipConservation 用 6 个电脑玩家连打若干手，验证不卡死、筹码守恒。
func TestBotGameChipConservation(t *testing.T) {
	ps := make([]*Player, MaxSeats)
	for i := range ps {
		ps[i] = &Player{Name: "bot", Seat: i, Chips: 2000, Bot: true, Status: Active}
	}
	g := NewGame(ps, 8)
	const start = 12000

	for hand := 0; hand < 120; hand++ {
		if g.Over {
			break
		}
		g.StartHand()
		guard := 0
		for g.Phase != PhaseHandOver && g.Phase != PhaseOver {
			if g.Acting < 0 {
				t.Fatalf("第 %d 手卡住：无人行动且未结束", g.HandNo)
			}
			p := g.Players[g.Acting]
			act, amt := g.BotAct(p.Seat)
			if err := g.Act(seatOf(g, p.Seat), act, amt); err != nil {
				var st []string
				for _, q := range g.Players {
					st = append(st, fmt.Sprintf("s%d:%s/%d/%d", q.Seat, q.Status, q.Chips, q.Bet))
				}
				t.Fatalf("第 %d 手 %s 动作 %s(%d) 非法: %v；阶段=%s 当前注=%d 底池=%d 玩家=%v",
					g.HandNo, p.Name, act, amt, err, g.Phase, g.CurrentBet, g.PotTotal(), st)
			}
			guard++
			if guard > 400 {
				t.Fatalf("第 %d 手动作次数异常", g.HandNo)
			}
		}
		sum := 0
		for _, p := range g.Players {
			sum += p.Chips
		}
		if sum != start {
			t.Fatalf("第 %d 手后筹码不守恒: %d != %d", g.HandNo, sum, start)
		}
	}
	t.Logf("共进行 %d 手，阶段 %s，赢家 %q", g.HandNo, g.Phase, g.WinnerName)
	if g.HandNo < 5 {
		t.Fatalf("对局推进过少，只打了 %d 手", g.HandNo)
	}
}

func seatOf(g *Game, seat int) int { return seat }

// TestEndWhenOneHumanLeft 验证「只剩最后一个真人就结束」这条自定义规则。
func TestEndWhenOneHumanLeft(t *testing.T) {
	ps := []*Player{
		{Seat: 0, Chips: 0, Name: "人甲"},
		{Seat: 1, Chips: 900, Name: "人乙"},
		{Seat: 2, Chips: 5000, Name: "电脑一", Bot: true},
		{Seat: 3, Chips: 3000, Name: "电脑二", Bot: true},
		{Seat: 4, Chips: 1000, Name: "电脑三", Bot: true},
		{Seat: 5, Chips: 2100, Name: "电脑四", Bot: true},
	}
	g := NewGame(ps, 10) // HumanAtStart = 2
	g.finishHand()
	if !g.Over {
		t.Fatalf("只剩一名真人时比赛应当结束")
	}
	if g.WinnerName != "人乙" {
		t.Fatalf("赢家应是幸存的真人，实际 %q", g.WinnerName)
	}
}

// TestSoloHumanBustEnds 单人对电脑时，真人出局即结束。
func TestSoloHumanBustEnds(t *testing.T) {
	ps := []*Player{
		{Seat: 0, Chips: 0, Name: "独狼"},
		{Seat: 1, Chips: 900, Name: "电脑一", Bot: true},
		{Seat: 2, Chips: 500, Name: "电脑二", Bot: true},
		{Seat: 3, Chips: 800, Name: "电脑三", Bot: true},
		{Seat: 4, Chips: 1200, Name: "电脑四", Bot: true},
		{Seat: 5, Chips: 2100, Name: "电脑五", Bot: true},
	}
	g := NewGame(ps, 10)
	g.finishHand()
	if !g.Over {
		t.Fatalf("真人出局后比赛应当结束")
	}
	if g.WinnerName != "电脑五" {
		t.Fatalf("赢家应是筹码最多的电脑，实际 %q", g.WinnerName)
	}
}

func TestHeadsUpShortSmallBlind(t *testing.T) {
	ps := []*Player{
		{Seat: 0, Name: "短码", Chips: 3},
		{Seat: 1, Name: "大码", Chips: 1000},
		{Seat: 2}, {Seat: 3}, {Seat: 4}, {Seat: 5},
	}
	g := NewGame(ps, 10)
	g.StartHand()
	if g.Phase == PhasePreflop && g.Acting >= 0 && !canAct(g.Players[g.Acting]) {
		t.Fatalf("行动位不能是全下玩家: acting=%d", g.Acting)
	}
	// 大码过牌后应直接发完公共牌摊牌
	if g.Phase == PhasePreflop {
		if err := g.Act(g.Acting, "check", 0); err != nil {
			t.Fatalf("过牌失败: %v", err)
		}
	}
	if g.Phase != PhaseHandOver && g.Phase != PhaseOver {
		t.Fatalf("应直接进入摊牌，实际 %s", g.Phase)
	}
	if len(g.Board) != 5 {
		t.Fatalf("应发完 5 张公共牌，实际 %d", len(g.Board))
	}
}

func TestForceFold(t *testing.T) {
	ps := []*Player{
		{Seat: 0, Chips: 1000}, {Seat: 1, Chips: 1000}, {Seat: 2, Chips: 1000},
		{Seat: 3}, {Seat: 4}, {Seat: 5},
	}
	g := NewGame(ps, 10)
	g.StartHand()
	acting := g.Acting
	g.ForceFold(acting)
	if g.Players[acting].Status != Folded {
		t.Fatalf("离开的玩家应被弃牌")
	}
	if g.Acting == acting {
		t.Fatalf("弃牌后行动位应推进")
	}
	sum := 0
	for _, p := range g.Players {
		sum += p.Chips + p.Bet
	}
	if sum != 3000 {
		t.Fatalf("筹码不守恒: %d", sum)
	}
}

func TestBotStyles(t *testing.T) {
	keys := BotStyleKeys()
	if len(keys) < 4 {
		t.Fatalf("性格种类太少: %d", len(keys))
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("性格键重复: %s", k)
		}
		seen[k] = true
		if BotStyleLabel(k) == "" {
			t.Fatalf("性格 %s 缺少中文名", k)
		}
	}

	w := BotTraits()
	if len(w) != len(keys) {
		t.Fatalf("权重数量应等于性格数量: %d vs %d", len(w), len(keys))
	}
	sum, max := 0.0, 0.0
	for _, v := range w {
		sum += v
		if v > max {
			max = v
		}
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("权重之和应为 1，实际 %v", sum)
	}
	if max < 0.5 {
		t.Fatalf("主人格权重应不低于 0.5，实际 %v", max)
	}
}

// TestMoodVaries 性格不是写死的：同一个电脑在不同手牌里会露出不同的一面。
func TestMoodVaries(t *testing.T) {
	ps := []*Player{
		{Seat: 0, Chips: 1000, Bot: true, Traits: []float64{0.65, 0.35, 0, 0, 0, 0}},
		{Seat: 1, Chips: 1000}, {Seat: 2, Chips: 1000},
		{Seat: 3, Chips: 1000}, {Seat: 4, Chips: 1000}, {Seat: 5, Chips: 1000},
	}
	g := NewGame(ps, 10)
	seen := map[int]bool{}
	aggro := 0
	for i := 0; i < 400; i++ {
		g.rollMoods()
		seen[ps[0].Mood] = true
		if ps[0].Mood == 1 {
			aggro++
		}
	}
	if len(seen) < 2 {
		t.Fatalf("性格应当随牌局变化，实际只出现 %d 种", len(seen))
	}
	if aggro == 0 || aggro > 400*0.6 {
		t.Fatalf("副人格出现频率不合理: %d/400", aggro)
	}
	if ps[1].Mood != 0 {
		t.Fatalf("没有性格权重的玩家应回落到稳健")
	}
}

func TestRevealOnlyWinner(t *testing.T) {
	deck := NewDeck()
	ps := []*Player{
		{Seat: 0, Chips: 1000, Winner: 120, Hole: [2]Card{deck[0], deck[1]}},
		{Seat: 1, Chips: 1000, Hole: [2]Card{deck[2], deck[3]}},
		{Seat: 2}, {Seat: 3}, {Seat: 4}, {Seat: 5},
	}
	g := NewGame(ps, 10)
	g.Phase = PhaseHandOver

	if g.Reveal(1) {
		t.Fatalf("没赢的人不该能主动亮牌")
	}
	if !g.Reveal(0) {
		t.Fatalf("赢家应该能主动亮牌")
	}
	if g.Reveal(0) {
		t.Fatalf("同一手不能重复亮牌")
	}
	if !ps[0].Shown {
		t.Fatalf("亮牌后应标记为已亮")
	}
}

func BenchmarkBotDecide(b *testing.B) {
	ps := make([]*Player, MaxSeats)
	for i := range ps {
		ps[i] = &Player{Seat: i, Chips: 1000, Status: Active, Bot: true}
	}
	ps[0].Hole = [2]Card{ParseCard("Ah"), ParseCard("Kh")}
	g := &Game{Players: ps, rnd: rand.New(rand.NewSource(3)), Phase: PhaseFlop,
		CurrentBet: 40, LastRaise: 40, MinRaiseTo: 80, BigBlind: 10, Acting: 0}
	g.Board = cards("Qs7d2c")
	for _, p := range ps {
		p.Bet = 40
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g.BotAct(0)
	}
}

func TestBlindLevelUp(t *testing.T) {
	g := NewGame([]*Player{
		{Seat: 0, Chips: 1000}, {Seat: 1, Chips: 1000}, {Seat: 2}, {Seat: 3}, {Seat: 4}, {Seat: 5},
	}, 2)
	if g.BigBlind != 10 {
		t.Fatalf("初始大盲应为 10")
	}
	g.finishHand()
	g.finishHand()
	if g.BigBlind != 20 {
		t.Fatalf("两手后应涨到 20，实际 %d", g.BigBlind)
	}
	_ = time.Now
}
