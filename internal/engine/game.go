package engine

import (
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"time"
)

// MaxSeats 是固定座位数，空位在开局时由电脑玩家补齐。
const MaxSeats = 6

// BlindLevels 是涨盲表，按「手数」推进。
var BlindLevels = [][2]int{
	{5, 10}, {10, 20}, {20, 40}, {40, 80}, {75, 150},
	{150, 300}, {300, 600}, {500, 1000}, {1000, 2000}, {2000, 4000},
}

type Phase string

const (
	PhaseIdle     Phase = "idle"
	PhasePreflop  Phase = "preflop"
	PhaseFlop     Phase = "flop"
	PhaseTurn     Phase = "turn"
	PhaseRiver    Phase = "river"
	PhaseHandOver Phase = "handover"
	PhaseOver     Phase = "over"
)

// Status 是玩家在一手牌内的状态。
type Status int

const (
	Active Status = iota
	Folded
	AllIn
	Out
)

func (s Status) String() string {
	switch s {
	case Active:
		return "active"
	case Folded:
		return "folded"
	case AllIn:
		return "allin"
	}
	return "out"
}

type Player struct {
	ID      string
	Name    string
	Bot     bool
	Managed bool      // 真人离开后由电脑托管
	Traits  []float64 // 性格权重，主人格占大头，副人格占小头
	Mood    int       // 本手牌表现出的性格下标
	Seat    int
	Chips   int
	Hole    [2]Card
	Bet     int // 本轮已下注
	Total   int // 本手累计投入（算边池用）
	Status  Status
	Acted   bool
	Action  string
	Winner  int
	Hand    string
	Shown   bool
}

type ShowResult struct {
	Seat   int    `json:"seat"`
	Name   string `json:"name"`
	Cards  []Card `json:"cards"`
	Hand   string `json:"hand"`
	Won    int    `json:"won"`
	Folded bool   `json:"folded"`
}

// Game 是一张牌桌的完整状态，所有规则判定都在服务端完成。
type Game struct {
	Players []*Player

	Dealer int
	SBSeat int
	BBSeat int

	SmallBlind int
	BigBlind   int
	Level      int

	HandsInLevel  int
	HandsPerLevel int
	HandNo        int

	Phase Phase
	Board []Card

	deck    []Card
	deckPos int

	CurrentBet       int
	LastRaise        int
	MinRaiseTo       int
	Acting           int
	raisesThisStreet int

	Over         bool
	WinnerName   string
	HumanAtStart int
	Eliminated   []string
	Showdown     []ShowResult
	HandEnded    time.Time

	rnd *rand.Rand
}

// NewGame 创建牌桌。players 长度必须等于 MaxSeats，空位已被电脑玩家填好。
func NewGame(players []*Player, handsPerLevel int) *Game {
	if handsPerLevel <= 0 {
		handsPerLevel = 12
	}
	g := &Game{
		Players:       players,
		Dealer:        -1,
		Acting:        -1,
		HandsPerLevel: handsPerLevel,
		rnd:           rand.New(rand.NewSource(time.Now().UnixNano())),
		Phase:         PhaseIdle,
	}
	g.applyLevel(0)
	for _, p := range players {
		if !p.Bot {
			g.HumanAtStart++
		}
	}
	return g
}

func (g *Game) applyLevel(level int) {
	if level < 0 {
		level = 0
	}
	if level >= len(BlindLevels) {
		level = len(BlindLevels) - 1
	}
	g.Level = level
	g.SmallBlind = BlindLevels[level][0]
	g.BigBlind = BlindLevels[level][1]
}

// Rand 暴露随机源给房间安排电脑玩家的思考延迟。
func (g *Game) Rand() *rand.Rand { return g.rnd }

// PotTotal 是本手所有已投入筹码之和。
func (g *Game) PotTotal() int {
	sum := 0
	for _, p := range g.Players {
		sum += p.Total
	}
	return sum
}

func (g *Game) inHandCount() int {
	n := 0
	for _, p := range g.Players {
		if p.Status != Folded && p.Status != Out {
			n++
		}
	}
	return n
}

func (g *Game) aliveCount() int {
	n := 0
	for _, p := range g.Players {
		if p.Chips > 0 {
			n++
		}
	}
	return n
}

func (g *Game) humanAlive() int {
	n := 0
	for _, p := range g.Players {
		if p.Chips > 0 && !p.Bot {
			n++
		}
	}
	return n
}

// AliveCount 返回还有筹码的玩家数（给界面用）。
func (g *Game) AliveCount() int { return g.aliveCount() }

// HumanAlive 返回还有筹码的真人玩家数。
func (g *Game) HumanAlive() int { return g.humanAlive() }

func (g *Game) canActCount() int {
	n := 0
	for _, p := range g.Players {
		if p.Status == Active && p.Chips > 0 {
			n++
		}
	}
	return n
}

func (g *Game) otherActive(seat int) int {
	n := 0
	for _, p := range g.Players {
		if p.Seat != seat && p.Status == Active && p.Chips > 0 {
			n++
		}
	}
	return n
}

func hasChips(p *Player) bool { return p.Chips > 0 }
func canAct(p *Player) bool   { return p.Status == Active && p.Chips > 0 }

// nextSeat 从 from 顺时针找第一个满足条件的座位。
func (g *Game) nextSeat(from int, pred func(*Player) bool) int {
	n := len(g.Players)
	for i := 1; i <= n; i++ {
		s := ((from+i)%n + n) % n
		if pred(g.Players[s]) {
			return s
		}
	}
	return -1
}

// orderFrom 返回从 seat 开始顺时针的座位序列（只在局玩家）。
func (g *Game) orderFrom(seat int) []int {
	n := len(g.Players)
	out := make([]int, 0, n)
	for i := 0; i < n; i++ {
		s := ((seat+i)%n + n) % n
		p := g.Players[s]
		if p.Status != Out && p.Status != Folded {
			out = append(out, s)
		}
	}
	return out
}

// StartHand 开始新的一手牌。
func (g *Game) StartHand() {
	if g.Over {
		return
	}
	if g.aliveCount() < 2 {
		g.Over = true
		g.Phase = PhaseOver
		return
	}

	g.HandNo++
	g.Phase = PhasePreflop
	g.Board = nil
	g.rollMoods()
	g.Showdown = nil
	g.CurrentBet = 0
	g.LastRaise = g.BigBlind
	g.MinRaiseTo = g.BigBlind
	g.Acting = -1
	g.raisesThisStreet = 0
	g.HandEnded = time.Time{}

	for _, p := range g.Players {
		p.Hole = [2]Card{}
		p.Bet = 0
		p.Total = 0
		p.Winner = 0
		p.Acted = false
		p.Action = ""
		p.Hand = ""
		p.Shown = false
		if p.Chips > 0 {
			p.Status = Active
		} else {
			p.Status = Out
		}
	}

	// 移动庄家
	g.Dealer = g.nextSeat(g.Dealer, hasChips)
	if g.Dealer < 0 {
		g.Over = true
		g.Phase = PhaseOver
		return
	}

	// 盲注位置：单挑时庄家就是小盲
	if g.inHandCount() == 2 {
		g.SBSeat = g.Dealer
		g.BBSeat = g.nextSeat(g.Dealer, hasChips)
	} else {
		g.SBSeat = g.nextSeat(g.Dealer, hasChips)
		g.BBSeat = g.nextSeat(g.SBSeat, hasChips)
	}

	g.postBlind(g.SBSeat, g.SmallBlind)
	g.postBlind(g.BBSeat, g.BigBlind)
	for _, p := range g.Players {
		if p.Bet > g.CurrentBet {
			g.CurrentBet = p.Bet
		}
		p.Acted = false
	}
	if g.CurrentBet < g.BigBlind {
		g.CurrentBet = g.BigBlind
	}
	g.LastRaise = g.BigBlind
	g.MinRaiseTo = g.CurrentBet + g.BigBlind

	// 发底牌
	g.deck = NewDeck()
	Shuffle(g.deck, g.rnd)
	g.deckPos = 0
	order := g.orderFrom(g.SBSeat)
	for round := 0; round < 2; round++ {
		for _, s := range order {
			p := g.Players[s]
			if p.Status == Out {
				continue
			}
			p.Hole[round] = g.drawCard()
		}
	}

	// 翻前第一个行动的人：单挑是小盲（庄家），多人是大盲下家
	if g.inHandCount() == 2 {
		g.Acting = g.SBSeat
		// 小盲可能因盲注就全下了，这时由大盲决定跟不跟
		if g.Acting < 0 || !canAct(g.Players[g.Acting]) {
			g.Acting = g.nextSeat(g.SBSeat, canAct)
		}
	} else {
		g.Acting = g.nextSeat(g.BBSeat, canAct)
	}
	if g.Acting < 0 || !canAct(g.Players[g.Acting]) {
		g.runOut()
	}
}

func (g *Game) postBlind(seat, amount int) {
	if seat < 0 {
		return
	}
	p := g.Players[seat]
	pay := amount
	if pay > p.Chips {
		pay = p.Chips
	}
	p.Chips -= pay
	p.Bet += pay
	p.Total += pay
	if p.Chips == 0 {
		p.Status = AllIn
	}
}

func (g *Game) drawCard() Card {
	if g.deckPos >= len(g.deck) {
		return 0
	}
	c := g.deck[g.deckPos]
	g.deckPos++
	return c
}

func (g *Game) draw(n int) []Card {
	out := make([]Card, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, g.drawCard())
	}
	return out
}

func (g *Game) burn() { g.drawCard() }

func (g *Game) bettingPhase() bool {
	switch g.Phase {
	case PhasePreflop, PhaseFlop, PhaseTurn, PhaseRiver:
		return true
	}
	return false
}

// Legal 返回某个座位当前可执行的动作，前端按钮和电脑玩家都用它。
type Legal struct {
	CanCheck   bool
	CanCall    bool
	CanRaise   bool
	CallAmount int
	MinRaiseTo int
	MaxRaiseTo int
}

func (g *Game) Legal(seat int) Legal {
	var l Legal
	if !g.bettingPhase() || seat != g.Acting || seat < 0 || seat >= len(g.Players) {
		return l
	}
	p := g.Players[seat]
	if p == nil || p.Status != Active {
		return l
	}
	toCall := g.CurrentBet - p.Bet
	if toCall < 0 {
		toCall = 0
	}
	l.CanCheck = toCall == 0
	l.CanCall = toCall > 0
	l.CallAmount = toCall
	if l.CallAmount > p.Chips {
		l.CallAmount = p.Chips
	}
	l.MaxRaiseTo = p.Bet + p.Chips
	if g.otherActive(seat) > 0 && l.MaxRaiseTo > g.CurrentBet {
		l.CanRaise = true
		l.MinRaiseTo = g.MinRaiseTo
		if l.MinRaiseTo > l.MaxRaiseTo {
			l.MinRaiseTo = l.MaxRaiseTo
		}
		if l.MinRaiseTo <= g.CurrentBet {
			l.MinRaiseTo = g.CurrentBet + 1
		}
	}
	return l
}

// Act 执行一个动作，调用前需确认 seat == g.Acting。
func (g *Game) Act(seat int, action string, amount int) error {
	if !g.bettingPhase() {
		return errors.New("现在不是下注阶段")
	}
	if seat != g.Acting {
		return errors.New("还没轮到你行动")
	}
	if seat < 0 || seat >= len(g.Players) {
		return errors.New("座位无效")
	}
	p := g.Players[seat]
	if p == nil || p.Status != Active {
		return errors.New("你现在不能行动")
	}

	switch action {
	case "fold":
		p.Status = Folded
		p.Acted = true
		p.Action = "弃牌"
	case "check":
		if p.Bet != g.CurrentBet {
			return errors.New("有注要跟，不能过牌")
		}
		p.Acted = true
		p.Action = "过牌"
	case "call":
		need := g.CurrentBet - p.Bet
		if need <= 0 {
			p.Acted = true
			p.Action = "过牌"
			break
		}
		pay := need
		if pay > p.Chips {
			pay = p.Chips
		}
		g.putIn(p, pay)
		if p.Status == AllIn {
			p.Action = fmt.Sprintf("全下 %d", pay)
		} else {
			p.Action = fmt.Sprintf("跟注 %d", pay)
		}
		p.Acted = true
	case "raise", "allin":
		to := amount
		if action == "allin" {
			to = p.Bet + p.Chips
		}
		if err := g.doRaise(p, to); err != nil {
			return err
		}
		p.Acted = true
	default:
		return errors.New("未知操作")
	}

	g.afterAction(seat)
	return nil
}

func (g *Game) putIn(p *Player, pay int) {
	if pay > p.Chips {
		pay = p.Chips
	}
	if pay <= 0 {
		return
	}
	p.Chips -= pay
	p.Bet += pay
	p.Total += pay
	if p.Chips == 0 && p.Status == Active {
		p.Status = AllIn
	}
}

func (g *Game) doRaise(p *Player, to int) error {
	maxTo := p.Bet + p.Chips
	if p.Chips <= 0 {
		return errors.New("没有筹码了")
	}
	if to > maxTo {
		to = maxTo
	}
	if to <= g.CurrentBet {
		// 筹码不够加注，只能全下跟注
		if to == maxTo {
			pay := p.Chips
			g.putIn(p, pay)
			p.Action = fmt.Sprintf("全下 %d", pay)
			return nil
		}
		return errors.New("加注必须高于当前注")
	}
	if g.otherActive(p.Seat) == 0 {
		return errors.New("对手都已全下，只能跟注或弃牌")
	}
	raiseSize := to - g.CurrentBet
	opening := g.CurrentBet == 0
	isAllIn := to == maxTo
	if !isAllIn && to < g.MinRaiseTo {
		return fmt.Errorf("最少要加注到 %d", g.MinRaiseTo)
	}

	pay := to - p.Bet
	g.putIn(p, pay)
	g.raisesThisStreet++

	if raiseSize >= g.LastRaise {
		// 完整加注：重开其他人的行动权
		g.LastRaise = raiseSize
		g.MinRaiseTo = to + raiseSize
		for _, o := range g.Players {
			if o.Seat != p.Seat && o.Status == Active {
				o.Acted = false
			}
		}
	} else {
		// 短筹码全下不足最小加注：不重开行动权
		g.MinRaiseTo = to + g.LastRaise
	}
	g.CurrentBet = to
	verb := "加注"
	if opening {
		verb = "下注"
	}
	if isAllIn {
		p.Action = fmt.Sprintf("全下 %d", to)
	} else {
		p.Action = fmt.Sprintf("%s %d", verb, to)
	}
	return nil
}

// Reveal 主动亮牌：只有本手赢家、且还没亮过牌时才允许。
func (g *Game) Reveal(seat int) bool {
	if g.Phase != PhaseHandOver || seat < 0 || seat >= len(g.Players) {
		return false
	}
	p := g.Players[seat]
	if p == nil || p.Shown || p.Winner <= 0 || !p.Hole[0].Valid() {
		return false
	}
	p.Shown = true
	return true
}

// ForceFold 让某个座位立即弃牌（玩家中途离开时用），不要求轮到他。
func (g *Game) ForceFold(seat int) {
	if !g.bettingPhase() || seat < 0 || seat >= len(g.Players) {
		return
	}
	p := g.Players[seat]
	if p == nil || p.Status == Folded || p.Status == Out || p.Status == AllIn {
		return
	}
	wasActing := g.Acting == seat
	p.Status = Folded
	p.Acted = true
	p.Action = "离开"
	if wasActing {
		g.afterAction(seat)
	}
}

// LeaveTable 让某个座位彻底退出本局：当前手弃牌，筹码留在桌上作死钱，人从牌局出局。
func (g *Game) LeaveTable(seat int) {
	if seat < 0 || seat >= len(g.Players) {
		return
	}
	p := g.Players[seat]
	if p == nil {
		return
	}
	wasActing := g.Acting == seat
	if g.bettingPhase() && p.Status != Folded && p.Status != Out {
		p.Status = Folded
		p.Acted = true
		p.Action = "离桌"
	}
	p.Managed = false
	p.Chips = 0
	p.Status = Out
	if wasActing {
		g.afterAction(seat)
	}
}

// CheckEnd 判定比赛是否结束（手牌结束后、或有人退桌后调用）。
func (g *Game) CheckEnd() {
	if g.Over {
		return
	}
	alive := g.aliveCount()
	humans := g.humanAlive()

	if alive <= 1 {
		g.Over = true
		g.Phase = PhaseOver
		for _, p := range g.Players {
			if p.Chips > 0 {
				g.WinnerName = p.Name
			}
		}
		if g.WinnerName == "" {
			g.WinnerName = "无人"
		}
		return
	}

	// 真人全部出局：比赛结束，筹码最多的电脑获胜
	if g.HumanAtStart > 0 && humans == 0 {
		g.Over = true
		g.Phase = PhaseOver
		best := 0
		for _, p := range g.Players {
			if p.Chips > best {
				best = p.Chips
				g.WinnerName = p.Name
			}
		}
		if g.WinnerName == "" {
			g.WinnerName = "电脑玩家"
		}
		return
	}

	// 人类只剩最后一个时比赛结束（开局至少两名人类才启用此规则）
	if g.HumanAtStart >= 2 && humans <= 1 {
		g.Over = true
		g.Phase = PhaseOver
		for _, p := range g.Players {
			if p.Chips > 0 && !p.Bot {
				g.WinnerName = p.Name
			}
		}
		if g.WinnerName == "" {
			g.WinnerName = "电脑玩家"
		}
	}
}

func (g *Game) afterAction(seat int) {
	g.Acting = -1
	if g.inHandCount() <= 1 {
		g.awardUncontested()
		return
	}
	if g.canActCount() == 0 {
		g.runOut()
		return
	}
	if g.roundComplete() {
		g.nextStreet()
		return
	}
	g.Acting = g.nextSeat(seat, canAct)
	if g.Acting < 0 {
		g.runOut()
	}
}

func (g *Game) roundComplete() bool {
	for _, p := range g.Players {
		if p.Status != Active {
			continue
		}
		if !p.Acted || p.Bet != g.CurrentBet {
			return false
		}
	}
	return true
}

func (g *Game) nextStreet() {
	for _, p := range g.Players {
		p.Bet = 0
	}
	g.CurrentBet = 0
	g.LastRaise = g.BigBlind
	g.MinRaiseTo = g.BigBlind
	g.raisesThisStreet = 0
	for _, p := range g.Players {
		if p.Status == Active {
			p.Acted = false
		}
	}

	switch g.Phase {
	case PhasePreflop:
		g.Phase = PhaseFlop
		g.burn()
		g.Board = append(g.Board, g.draw(3)...)
	case PhaseFlop:
		g.Phase = PhaseTurn
		g.burn()
		g.Board = append(g.Board, g.draw(1)...)
	case PhaseTurn:
		g.Phase = PhaseRiver
		g.burn()
		g.Board = append(g.Board, g.draw(1)...)
	case PhaseRiver:
		g.showdown()
		return
	}

	if g.canActCount() <= 1 {
		g.runOut()
		return
	}
	g.Acting = g.nextSeat(g.Dealer, canAct)
	if g.Acting < 0 {
		g.runOut()
	}
}

// runOut 把剩余公共牌一次发完并摊牌（所有人都已全下）。
func (g *Game) runOut() {
	for len(g.Board) < 5 {
		g.burn()
		if len(g.Board) == 0 {
			g.Board = append(g.Board, g.draw(3)...)
		} else {
			g.Board = append(g.Board, g.draw(1)...)
		}
		if g.Phase == PhasePreflop {
			g.Phase = PhaseFlop
		} else if g.Phase == PhaseFlop {
			g.Phase = PhaseTurn
		} else {
			g.Phase = PhaseRiver
		}
	}
	g.showdown()
}

// refundUncalled 把没人跟注的部分退回（只对未弃牌的最高投入者）。
func (g *Game) refundUncalled() {
	maxIdx, maxV := -1, 0
	for i, p := range g.Players {
		if p.Total > maxV {
			maxV = p.Total
			maxIdx = i
		}
	}
	if maxIdx < 0 {
		return
	}
	second := 0
	for i, p := range g.Players {
		if i != maxIdx && p.Total > second {
			second = p.Total
		}
	}
	p := g.Players[maxIdx]
	if maxV > second && p.Status != Folded && p.Status != Out {
		p.Chips += maxV - second
		p.Total = second
	}
}

func (g *Game) showdown() {
	g.Phase = PhaseHandOver
	g.HandEnded = time.Now()
	g.refundUncalled()

	inHand := make([]*Player, 0, len(g.Players))
	vals := make(map[int]HandValue)
	for _, p := range g.Players {
		if p.Status == Folded || p.Status == Out {
			continue
		}
		cards := make([]Card, 0, 7)
		cards = append(cards, p.Hole[0], p.Hole[1])
		cards = append(cards, g.Board...)
		v := Best(cards)
		vals[p.Seat] = v
		p.Hand = Describe(v)
		p.Shown = true
		inHand = append(inHand, p)
	}
	if len(inHand) == 0 {
		g.finishHand()
		return
	}

	g.distribute(vals)

	for _, p := range inHand {
		g.Showdown = append(g.Showdown, ShowResult{
			Seat:  p.Seat,
			Name:  p.Name,
			Cards: []Card{p.Hole[0], p.Hole[1]},
			Hand:  p.Hand,
			Won:   p.Winner,
		})
	}
	g.finishHand()
}

// distribute 按累计投入分层结算主池与边池。
func (g *Game) distribute(vals map[int]HandValue) {
	levels := make([]int, 0, len(g.Players))
	for _, p := range g.Players {
		if p.Total > 0 {
			levels = append(levels, p.Total)
		}
	}
	sort.Ints(levels)
	uniq := levels[:0]
	prevLv := -1
	for _, lv := range levels {
		if lv != prevLv {
			uniq = append(uniq, lv)
			prevLv = lv
		}
	}
	levels = uniq

	prev := 0
	leftover := 0
	for _, lv := range levels {
		amount := 0
		for _, p := range g.Players {
			lo := p.Total
			if lo > prev {
				lo = prev
			}
			hi := p.Total
			if hi > lv {
				hi = lv
			}
			if hi > lo {
				amount += hi - lo
			}
		}
		if amount > 0 {
			elig := make([]*Player, 0, len(g.Players))
			for _, p := range g.Players {
				if p.Status != Folded && p.Status != Out && p.Total >= lv {
					elig = append(elig, p)
				}
			}
			if len(elig) == 0 {
				leftover += amount
			} else {
				g.awardBest(elig, vals, amount)
			}
		}
		prev = lv
	}

	if leftover > 0 {
		elig := make([]*Player, 0, len(g.Players))
		for _, p := range g.Players {
			if p.Status != Folded && p.Status != Out {
				elig = append(elig, p)
			}
		}
		if len(elig) > 0 {
			g.awardBest(elig, vals, leftover)
		}
	}
}

func (g *Game) awardBest(elig []*Player, vals map[int]HandValue, amount int) {
	if amount <= 0 || len(elig) == 0 {
		return
	}
	best := vals[elig[0].Seat]
	winners := []*Player{elig[0]}
	for _, p := range elig[1:] {
		switch vals[p.Seat].Compare(best) {
		case 1:
			best = vals[p.Seat]
			winners = []*Player{p}
		case 0:
			winners = append(winners, p)
		}
	}
	g.payout(winners, amount)
}

// payout 平分底池，除不尽的零头从庄家左手边开始发。
func (g *Game) payout(winners []*Player, amount int) {
	if len(winners) == 0 || amount <= 0 {
		return
	}
	share := amount / len(winners)
	rem := amount % len(winners)
	for _, w := range winners {
		w.Chips += share
		w.Winner += share
	}
	if rem == 0 {
		return
	}
	n := len(g.Players)
	for i := 1; i <= n && rem > 0; i++ {
		s := (g.Dealer + i) % n
		for _, w := range winners {
			if w.Seat == s {
				w.Chips++
				w.Winner++
				rem--
				break
			}
		}
	}
	// 理论上不会走到这里，兜底防止筹码丢失
	for _, w := range winners {
		if rem <= 0 {
			break
		}
		w.Chips++
		w.Winner++
		rem--
	}
}

// awardUncontested 只剩一人没弃牌时直接收池。
func (g *Game) awardUncontested() {
	var win *Player
	for _, p := range g.Players {
		if p.Status != Folded && p.Status != Out {
			win = p
		}
	}
	if win == nil {
		g.Phase = PhaseHandOver
		g.HandEnded = time.Now()
		g.finishHand()
		return
	}
	amount := g.PotTotal()
	win.Chips += amount
	win.Winner = amount
	g.Showdown = nil
	g.Phase = PhaseHandOver
	g.HandEnded = time.Now()
	g.finishHand()
}

// finishHand 处理淘汰、涨盲与比赛结束判定。
func (g *Game) finishHand() {
	for _, p := range g.Players {
		if p.Chips <= 0 && p.Status != Out {
			p.Status = Out
			g.Eliminated = append(g.Eliminated, p.Name)
		}
	}

	g.HandsInLevel++
	if g.HandsInLevel >= g.HandsPerLevel && g.Level < len(BlindLevels)-1 {
		g.HandsInLevel = 0
		g.applyLevel(g.Level + 1)
	}

	g.CheckEnd()
}
