package engine

// 电脑玩家的决策：蒙特卡洛算胜率 + 底池赔率 + 少量随机化。
// 强度定位在「中等」——会算赔率、会弃掉明显落后的牌，也会偶尔诈唬，
// 但不做范围建模和剥削，不会碾压人。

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

	eq := g.equity(seat, 280)
	eq += (g.rnd.Float64() - 0.5) * 0.04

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

	if g.Phase == PhasePreflop {
		return g.botPreflop(p, l, edge, eq, odds, toCall)
	}

	if toCall == 0 {
		if !l.CanRaise {
			return "check", 0
		}
		if edge > 0.18 && g.rnd.Float64() < 0.75 {
			return "raise", g.betSize(pot, 0.6, l)
		}
		if edge > 0.04 && g.rnd.Float64() < 0.35 {
			return "raise", g.betSize(pot, 0.45, l)
		}
		if edge < -0.10 && g.rnd.Float64() < 0.12 {
			return "raise", g.betSize(pot, 0.45, l) // 诈唬
		}
		return "check", 0
	}

	// 面对下注：先看赔率
	if eq < odds+0.03 {
		if toCall <= p.Chips/8 && g.rnd.Float64() < 0.08 {
			return "call", 0 // 偶尔抓诈唬
		}
		return "fold", 0
	}
	if l.CanRaise && eq > odds+0.28 && edge > 0.20 && g.raisesThisStreet < 3 && g.rnd.Float64() < 0.45 {
		return "raise", g.betSize(pot, 0.7, l)
	}
	return "call", 0
}

// botPreflop 用「相对随机牌的强度」决定翻前动作，尺度控制在 3 倍大盲左右。
func (g *Game) botPreflop(p *Player, l Legal, edge, eq, odds float64, toCall int) (string, int) {
	if toCall == 0 {
		if l.CanRaise && edge > 0.10 && g.raisesThisStreet == 0 && g.rnd.Float64() < 0.7 {
			if amt, ok := g.preflopAmount(p, l); ok {
				return "raise", amt
			}
		}
		return "check", 0
	}
	if l.CanRaise && edge > 0.22 && g.raisesThisStreet < 3 && g.rnd.Float64() < 0.7 {
		if amt, ok := g.preflopAmount(p, l); ok {
			return "raise", amt
		}
	}
	if edge > 0.08 {
		return "call", 0
	}
	if toCall <= 3*g.BigBlind && eq > odds+0.01 && g.rnd.Float64() < 0.7 {
		return "call", 0
	}
	return "fold", 0
}

func (g *Game) preflopAmount(p *Player, l Legal) (int, bool) {
	to := g.CurrentBet * 3
	if to < g.BigBlind*3 {
		to = g.BigBlind * 3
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
