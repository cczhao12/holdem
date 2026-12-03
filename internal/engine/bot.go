package engine

import "math/rand"

// 电脑玩家的决策：蒙特卡洛算胜率 + 底池赔率 + 少量随机化。
// 每个电脑带一种性格（稳健/谨慎/激进/诈唬/跟注/莽夫），
// 性格只改阈值和概率，不增加算力开销。

type botStyle struct {
	Key       string
	Label     string
	Tight     float64 // 加到胜率/赔率阈值上的保守量，正数更谨慎
	Bluff     float64 // 诈唬频率倍率
	Aggr      float64 // 主动下注/加注频率倍率
	Size      float64 // 下注尺度倍率
	CallDown  float64 // 抓诈唬（该弃不弃）频率倍率
	MaxRaises int     // 单条街最多加注次数
	Shove     float64 // 有牌力时直接推全下的概率
}

var botStyles = []botStyle{
	{Key: "solid", Label: "稳健", Tight: 0, Bluff: 1, Aggr: 1, Size: 1, CallDown: 1, MaxRaises: 3},
	{Key: "tight", Label: "谨慎", Tight: 0.07, Bluff: 0.35, Aggr: 0.7, Size: 0.85, CallDown: 0.4, MaxRaises: 2},
	{Key: "aggro", Label: "激进", Tight: -0.05, Bluff: 1.6, Aggr: 1.35, Size: 1.15, CallDown: 1.2, MaxRaises: 4, Shove: 0.01},
	{Key: "bluff", Label: "诈唬", Tight: -0.02, Bluff: 2.6, Aggr: 1.5, Size: 1.2, CallDown: 0.8, MaxRaises: 4, Shove: 0.01},
	{Key: "caller", Label: "跟注", Tight: -0.06, Bluff: 0.3, Aggr: 0.45, Size: 0.8, CallDown: 3, MaxRaises: 1},
	{Key: "maniac", Label: "莽夫", Tight: -0.10, Bluff: 2, Aggr: 1.9, Size: 1.35, CallDown: 2, MaxRaises: 5, Shove: 0.06},
}

// BotStyleKeys 返回全部性格键，房间用它给电脑分配互不相同的风格。
func BotStyleKeys() []string {
	keys := make([]string, 0, len(botStyles))
	for _, s := range botStyles {
		keys = append(keys, s.Key)
	}
	return keys
}

// BotStyleLabel 返回性格的中文名。
func BotStyleLabel(key string) string {
	for _, s := range botStyles {
		if s.Key == key {
			return s.Label
		}
	}
	return botStyles[0].Label
}

// BotTraits 生成一组性格权重：主人格占一半以上，另外 1–2 个副人格分剩下的。
func BotTraits() []float64 {
	n := len(botStyles)
	w := make([]float64, n)
	primary := rand.Intn(n)
	main := 0.5 + rand.Float64()*0.2 // 主人格 50%–70%
	w[primary] = main
	rest := 1 - main

	count := 1
	if rand.Float64() < 0.5 {
		count = 2
	}
	picks := make([]int, 0, 2)
	for len(picks) < count {
		j := rand.Intn(n)
		if j == primary {
			continue
		}
		dup := false
		for _, k := range picks {
			if k == j {
				dup = true
			}
		}
		if !dup {
			picks = append(picks, j)
		}
	}
	if len(picks) == 1 {
		w[picks[0]] = rest
	} else {
		a := 0.35 + rand.Float64()*0.3
		w[picks[0]] = rest * a
		w[picks[1]] = rest * (1 - a)
	}
	return w
}

// pickWeighted 按权重随机挑一个下标。
func pickWeighted(rnd *rand.Rand, w []float64) int {
	sum := 0.0
	for _, v := range w {
		sum += v
	}
	if sum <= 0 {
		return 0
	}
	x := rnd.Float64() * sum
	for i, v := range w {
		x -= v
		if x <= 0 {
			return i
		}
	}
	return len(w) - 1
}

// rollMoods 每手牌开始前给每个电脑重新定一次「本手性格」，
// 主人格权重最大，但不是每手都按主人格来，偶尔会露出别的面。
func (g *Game) rollMoods() {
	for _, p := range g.Players {
		if p == nil || (!p.Bot && !p.Managed) || len(p.Traits) != len(botStyles) {
			continue
		}
		p.Mood = pickWeighted(g.rnd, p.Traits)
	}
}

func styleOf(p *Player) botStyle {
	if p.Mood >= 0 && p.Mood < len(botStyles) {
		return botStyles[p.Mood]
	}
	return botStyles[0]
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// BotWantsReveal 电脑是否愿意主动亮牌。
// 逻辑接近真人：牌力越强越愿意给别人看；拿弱牌赢下时通常盖掉，
// 但爱诈唬/凶的性格会偶尔亮出来做形象。
func (g *Game) BotWantsReveal(seat int) bool {
	p := g.Players[seat]
	if p == nil || p.Shown || p.Winner <= 0 || !p.Hole[0].Valid() {
		return false
	}
	st := styleOf(p)

	var chance float64
	if len(g.Board) < 3 {
		// 翻前就收下，没摊牌，亮出来多半是广告
		chance = 0.18
	} else {
		cards := make([]Card, 0, 7)
		cards = append(cards, p.Hole[0], p.Hole[1])
		cards = append(cards, g.Board...)
		switch cat := Best(cards).Cat; {
		case cat >= CatFullHouse:
			chance = 0.80
		case cat >= CatStraight:
			chance = 0.55
		case cat == CatTrips:
			chance = 0.42
		case cat == CatTwoPair:
			chance = 0.30
		case cat == CatPair:
			chance = 0.15
		default:
			chance = 0.05
		}
	}
	chance *= 0.55 + 0.45*st.Bluff
	chance *= 0.7 + 0.3*st.Aggr
	if chance > 0.9 {
		chance = 0.9
	}
	return g.rnd.Float64() < chance
}

// BotAct 返回电脑玩家要执行的动作与金额。
func (g *Game) BotAct(seat int) (string, int) {
	p := g.Players[seat]
	if p == nil {
		return "check", 0
	}
	l := g.Legal(seat)
	if !l.CanCheck && !l.CanCall {
		return "check", 0
	}
	st := styleOf(p)

	eq := g.equity(seat, 280)
	eq += (g.rnd.Float64() - 0.5) * 0.05

	opps := g.inHandCount() - 1
	if opps < 1 {
		opps = 1
	}
	edge := eq - 1.0/float64(opps+1) // 比「随机牌的平均胜率」强多少

	pot := g.PotTotal()
	toCall := g.CurrentBet - p.Bet
	if toCall < 0 {
		toCall = 0
	}
	odds := 0.0
	if toCall > 0 {
		odds = float64(toCall) / float64(pot+toCall)
	}

	// 莽夫偶尔直接推全下
	if st.Shove > 0 && l.CanRaise && g.raisesThisStreet == 0 &&
		edge > 0.05 && g.rnd.Float64() < st.Shove {
		return "allin", 0
	}

	if g.Phase == PhasePreflop {
		return g.botPreflop(p, l, st, edge, eq, odds, toCall)
	}

	if toCall == 0 {
		if !l.CanRaise {
			return "check", 0
		}
		if edge > 0.18+st.Tight && g.rnd.Float64() < clamp01(0.75*st.Aggr) {
			return "raise", g.betSize(pot, 0.6*st.Size, l)
		}
		if edge > 0.04+st.Tight && g.rnd.Float64() < clamp01(0.35*st.Aggr) {
			return "raise", g.betSize(pot, 0.45*st.Size, l)
		}
		if edge < -0.10+st.Tight && g.rnd.Float64() < clamp01(0.12*st.Bluff) {
			return "raise", g.betSize(pot, 0.45*st.Size, l) // 诈唬
		}
		return "check", 0
	}

	// 面对下注：先看赔率
	if eq < odds+0.03+st.Tight {
		if toCall <= p.Chips/8 && g.rnd.Float64() < clamp01(0.08*st.CallDown) {
			return "call", 0 // 偶尔抓诈唬
		}
		return "fold", 0
	}
	if l.CanRaise && eq > odds+0.28+st.Tight && edge > 0.20+st.Tight &&
		g.raisesThisStreet < st.MaxRaises && g.rnd.Float64() < clamp01(0.45*st.Aggr) {
		return "raise", g.betSize(pot, 0.7*st.Size, l)
	}
	return "call", 0
}

// botPreflop 用「相对随机牌的强度」决定翻前动作，尺度控制在 3 倍大盲左右。
func (g *Game) botPreflop(p *Player, l Legal, st botStyle, edge, eq, odds float64, toCall int) (string, int) {
	if toCall == 0 {
		if l.CanRaise && edge > 0.10+st.Tight && g.raisesThisStreet == 0 &&
			g.rnd.Float64() < clamp01(0.7*st.Aggr) {
			if amt, ok := g.preflopAmount(p, l, st); ok {
				return "raise", amt
			}
		}
		return "check", 0
	}
	if l.CanRaise && edge > 0.22+st.Tight && g.raisesThisStreet < st.MaxRaises &&
		g.rnd.Float64() < clamp01(0.7*st.Aggr) {
		if amt, ok := g.preflopAmount(p, l, st); ok {
			return "raise", amt
		}
	}
	if edge > 0.08+st.Tight {
		return "call", 0
	}
	if toCall <= 3*g.BigBlind && eq > odds+0.01+st.Tight &&
		g.rnd.Float64() < clamp01(0.7*st.CallDown) {
		return "call", 0
	}
	return "fold", 0
}

func (g *Game) preflopAmount(p *Player, l Legal, st botStyle) (int, bool) {
	mult := 3 * st.Size
	if mult < 2.5 {
		mult = 2.5
	}
	if mult > 4 {
		mult = 4
	}
	to := int(float64(g.CurrentBet) * mult)
	if min := int(float64(g.BigBlind) * mult); to < min {
		to = min
	}
	if to < l.MinRaiseTo {
		to = l.MinRaiseTo
	}
	// 开局不把筹码一把推光：超过三分之一记分牌就改为跟注
	if to > p.Bet+p.Chips/3 {
		return 0, false
	}
	if to > l.MaxRaiseTo {
		to = l.MaxRaiseTo
	}
	if to <= g.CurrentBet {
		return 0, false
	}
	return to, true
}

// betSize 把下注额对齐到大盲的整数倍，并夹在合法区间内。
func (g *Game) betSize(pot int, frac float64, l Legal) int {
	if l.MaxRaiseTo <= l.MinRaiseTo {
		return l.MaxRaiseTo
	}
	to := g.CurrentBet + int(float64(pot)*frac)
	bb := g.BigBlind
	if bb > 0 {
		to = ((to + bb/2) / bb) * bb
	}
	if to < l.MinRaiseTo {
		to = l.MinRaiseTo
	}
	if to > l.MaxRaiseTo {
		to = l.MaxRaiseTo
	}
	return to
}

// equity 用蒙特卡洛模拟当前手牌的胜率（平局按份数折算）。
func (g *Game) equity(seat, iters int) float64 {
	p := g.Players[seat]
	used := make(map[Card]bool, 20)
	used[p.Hole[0]] = true
	used[p.Hole[1]] = true
	for _, c := range g.Board {
		used[c] = true
	}
	unseen := make([]Card, 0, 52)
	for _, c := range NewDeck() {
		if !used[c] {
			unseen = append(unseen, c)
		}
	}

	opps := 0
	for _, q := range g.Players {
		if q.Seat != seat && q.Status != Folded && q.Status != Out {
			opps++
		}
	}
	if opps < 1 {
		opps = 1
	}
	need := 5 - len(g.Board)

	wins := 0.0
	for it := 0; it < iters; it++ {
		perm := g.rnd.Perm(len(unseen))
		idx := 0
		board := make([]Card, len(g.Board), 5)
		copy(board, g.Board)
		for j := 0; j < need; j++ {
			board = append(board, unseen[perm[idx]])
			idx++
		}
		mine := make([]Card, 0, 7)
		mine = append(mine, p.Hole[0], p.Hole[1])
		mine = append(mine, board...)
		mv := Best(mine)

		lost := false
		tie := 0
		for o := 0; o < opps; o++ {
			if idx+1 >= len(unseen) {
				break
			}
			oh := make([]Card, 0, 7)
			oh = append(oh, unseen[perm[idx]], unseen[perm[idx+1]])
			idx += 2
			oh = append(oh, board...)
			switch Best(oh).Compare(mv) {
			case 1:
				lost = true
			case 0:
				tie++
			}
			if lost {
				break
			}
		}
		if lost {
			continue
		}
		wins += 1.0 / float64(tie+1)
	}
	if iters <= 0 {
		return 0.5
	}
	return wins / float64(iters)
}
