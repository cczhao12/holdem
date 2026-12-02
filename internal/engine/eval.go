package engine

// 牌型等级，数值越大越强。
const (
	CatHighCard = iota
	CatPair
	CatTwoPair
	CatTrips
	CatStraight
	CatFlush
	CatFullHouse
	CatQuads
	CatStraightFlush
)

var catNames = [...]string{
	"高牌", "一对", "两对", "三条", "顺子", "同花", "葫芦", "四条", "同花顺",
}

// HandValue 是可逐位比较的牌力：先比牌型，再依次比关键点数。
type HandValue struct {
	Cat int
	K   [5]int
}

// Compare 返回 1 表示更强，-1 更弱，0 完全相同（平分）。
func (h HandValue) Compare(o HandValue) int {
	if h.Cat != o.Cat {
		if h.Cat > o.Cat {
			return 1
		}
		return -1
	}
	for i := 0; i < 5; i++ {
		if h.K[i] != o.K[i] {
			if h.K[i] > o.K[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

// Evaluate5 评估恰好 5 张牌。
func Evaluate5(c [5]Card) HandValue {
	var cnt [15]int
	for _, x := range c {
		cnt[x.Rank()]++
	}
	flush := true
	for i := 1; i < 5; i++ {
		if c[i].Suit() != c[0].Suit() {
			flush = false
			break
		}
	}

	// 去重点数，降序
	var uniq []int
	for r := 14; r >= 2; r-- {
		if cnt[r] > 0 {
			uniq = append(uniq, r)
		}
	}

	straightHigh := 0
	if len(uniq) == 5 {
		if uniq[0]-uniq[4] == 4 {
			straightHigh = uniq[0]
		} else if uniq[0] == 14 && uniq[1] == 5 && uniq[4] == 2 {
			straightHigh = 5 // A-2-3-4-5
		}
	}
	if flush && straightHigh > 0 {
		return HandValue{Cat: CatStraightFlush, K: [5]int{straightHigh}}
	}

	quad, trip, pairs := 0, 0, []int{}
	for _, r := range uniq {
		switch cnt[r] {
		case 4:
			quad = r
		case 3:
			trip = r
		case 2:
			pairs = append(pairs, r)
		}
	}

	// 除指定点数外，取前 n 大的单牌
	kickers := func(exclude map[int]bool, n int) []int {
		out := make([]int, 0, n)
		for _, r := range uniq {
			if exclude[r] {
				continue
			}
			out = append(out, r)
			if len(out) == n {
				break
			}
		}
		for len(out) < n {
			out = append(out, 0)
		}
		return out
	}

	if quad > 0 {
		k := kickers(map[int]bool{quad: true}, 1)
		return HandValue{Cat: CatQuads, K: [5]int{quad, k[0]}}
	}
	if trip > 0 {
		// 葫芦：三张 + 另一组两张（可能是另一个三条）
		pair := 0
		for _, r := range uniq {
			if r == trip {
				continue
			}
			if cnt[r] >= 2 {
				pair = r
				break
			}
		}
		if pair > 0 {
			return HandValue{Cat: CatFullHouse, K: [5]int{trip, pair}}
		}
	}
	if flush {
		return HandValue{Cat: CatFlush, K: [5]int{uniq[0], uniq[1], uniq[2], uniq[3], uniq[4]}}
	}
	if straightHigh > 0 {
		return HandValue{Cat: CatStraight, K: [5]int{straightHigh}}
	}
	if trip > 0 {
		k := kickers(map[int]bool{trip: true}, 2)
		return HandValue{Cat: CatTrips, K: [5]int{trip, k[0], k[1]}}
	}
	if len(pairs) >= 2 {
		k := kickers(map[int]bool{pairs[0]: true, pairs[1]: true}, 1)
		return HandValue{Cat: CatTwoPair, K: [5]int{pairs[0], pairs[1], k[0]}}
	}
	if len(pairs) == 1 {
		k := kickers(map[int]bool{pairs[0]: true}, 3)
		return HandValue{Cat: CatPair, K: [5]int{pairs[0], k[0], k[1], k[2]}}
	}
	return HandValue{Cat: CatHighCard, K: [5]int{uniq[0], uniq[1], uniq[2], uniq[3], uniq[4]}}
}

// Best 从 5~7 张牌中挑出最强的 5 张（7 张时遍历 21 种组合）。
func Best(cards []Card) HandValue {
	best := HandValue{Cat: -1}
	n := len(cards)
	if n < 5 {
		return best
	}
	var combo [5]Card
	var rec func(start, depth int)
	rec = func(start, depth int) {
		if depth == 5 {
			v := Evaluate5(combo)
			if v.Compare(best) > 0 {
				best = v
			}
			return
		}
		for i := start; i <= n-(5-depth); i++ {
			combo[depth] = cards[i]
			rec(i+1, depth+1)
		}
	}
	rec(0, 0)
	return best
}

// HandName 返回牌型中文名。
func HandName(v HandValue) string {
	if v.Cat < 0 || v.Cat >= len(catNames) {
		return ""
	}
	if v.Cat == CatStraightFlush && v.K[0] == 14 {
		return "皇家同花顺"
	}
	return catNames[v.Cat]
}

// Describe 返回带关键点数的描述，例如「一对 A」「葫芦 K 带 8」。
func Describe(v HandValue) string {
	name := HandName(v)
	switch v.Cat {
	case CatPair:
		return name + " " + RankName(v.K[0])
	case CatTwoPair:
		return name + " " + RankName(v.K[0]) + "/" + RankName(v.K[1])
	case CatTrips:
		return name + " " + RankName(v.K[0])
	case CatStraight, CatFlush, CatHighCard, CatStraightFlush:
		return name + "，" + RankName(v.K[0]) + " 高"
	case CatFullHouse:
		return name + " " + RankName(v.K[0]) + " 带 " + RankName(v.K[1])
	case CatQuads:
		return name + " " + RankName(v.K[0])
	}
	return name
}
