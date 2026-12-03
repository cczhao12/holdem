package app

import (
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand"
	"strings"
	"sync"
	"time"

	"holdem/internal/engine"
)

const (
	StartingChips = 2000 // 起始筹码，淘汰后不补
	HandsPerLevel = 12   // 每 12 手涨一次盲
	TurnSeconds   = 25   // 人类玩家行动时限
	HandPause     = 6    // 摊牌后停留秒数
)

var botNames = []string{
	"梅西", "C罗", "凯恩", "哈兰德", "亚马尔", "贝林厄姆",
	"维尼修斯", "萨拉赫", "德布劳内", "罗德里", "佩德里", "福登",
}

type Member struct {
	ID     string
	Name   string
	Seat   int
	Client *Client
	Online bool
}

type ChatLine struct {
	Name      string `json:"name"`
	Text      string `json:"text"`
	Spectator bool   `json:"spectator"`
	At        string `json:"at"`
}

type chatBubble struct {
	Text  string
	Until time.Time
}

type Client struct {
	conn   *wsConn
	send   chan []byte
	member *Member
	mu     sync.Mutex
	closed bool
}

func (c *Client) sendJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.send <- b:
	default:
		// 客户端太慢，丢弃这一帧
	}
}

func (c *Client) close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.send)
	}
	c.mu.Unlock()
	c.conn.conn.Close()
}

func (c *Client) writeLoop() {
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case b, ok := <-c.send:
			if !ok {
				return
			}
			if err := c.conn.WriteFrame(0x1, b); err != nil {
				return
			}
		case <-ping.C:
			if err := c.conn.WriteFrame(0x9, nil); err != nil {
				return
			}
		}
	}
}

type Room struct {
	mu      sync.Mutex
	seats   [engine.MaxSeats]*Member
	members map[string]*Member
	clients map[*Client]bool
	game    *engine.Game

	started   bool
	humans    int
	log       []string
	chat      []ChatLine
	bubbles   map[int]chatBubble
	ready     map[string]bool
	botAt     time.Time
	handEndAt time.Time
	revealAt  time.Time
	pausePlus bool
	turnEnd   time.Time
	turnSecs  int
	botSeeded int
}

func NewRoom() *Room {
	r := &Room{
		members:  make(map[string]*Member),
		clients:  make(map[*Client]bool),
		bubbles:  make(map[int]chatBubble),
		ready:    make(map[string]bool),
		turnSecs: TurnSeconds,
	}
	go r.loop()
	return r
}

func (r *Room) loop() {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		r.tick()
		r.broadcast()
	}
}

func (r *Room) tick() {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.game
	if g == nil || !r.started {
		return
	}
	now := time.Now()
	switch g.Phase {
	case engine.PhaseOver:
		return
	case engine.PhaseHandOver:
		if r.handEndAt.IsZero() {
			r.handEndAt = g.HandEnded.Add(HandPause * time.Second)
			r.pausePlus = false
			r.revealAt = time.Time{}
			if r.botRevealPendingLocked() {
				// 留一点时间先让结果落地，再让电脑决定亮不亮
				r.revealAt = now.Add(1200 * time.Millisecond)
			}
			return
		}
		if !r.revealAt.IsZero() && !now.Before(r.revealAt) {
			r.applyBotRevealsLocked()
			r.revealAt = time.Time{}
		}
		if now.Before(r.handEndAt) {
			return
		}
		r.handEndAt = time.Time{}
		if g.Over {
			return
		}
		r.startHandLocked()
		return
	}

	if g.Acting < 0 {
		return
	}
	p := g.Players[g.Acting]
	if p == nil || p.Status != engine.Active {
		return
	}
	if p.Bot || p.Managed {
		if r.botAt.IsZero() {
			r.botAt = now.Add(time.Duration(600+g.Rand().Intn(900)) * time.Millisecond)
			return
		}
		if now.Before(r.botAt) {
			return
		}
		act, amt := g.BotAct(p.Seat)
		r.botAt = time.Time{}
		r.actLocked(p.Seat, act, amt)
		return
	}

	if r.turnEnd.IsZero() {
		r.turnEnd = now.Add(time.Duration(r.turnSecs) * time.Second)
		return
	}
	if now.After(r.turnEnd) {
		l := g.Legal(p.Seat)
		r.turnEnd = time.Time{}
		if l.CanCheck {
			r.addLogLocked(p.Name + " 超时，自动过牌")
			r.actLocked(p.Seat, "check", 0)
		} else {
			r.addLogLocked(p.Name + " 超时，自动弃牌")
			r.actLocked(p.Seat, "fold", 0)
		}
	}
}

func (r *Room) startHandLocked() {
	g := r.game
	if g == nil {
		return
	}
	before := g.Phase
	g.StartHand()
	r.botAt = time.Time{}
	r.turnEnd = time.Time{}
	r.handEndAt = time.Time{}
	if g.Phase != engine.PhaseOver {
		r.addLogLocked(fmt.Sprintf("—— 第 %d 手 · 盲注 %d/%d ——", g.HandNo, g.SmallBlind, g.BigBlind))
	}
	r.syncLocked(before)
}

func (r *Room) actLocked(seat int, action string, amount int) {
	g := r.game
	if g == nil || seat < 0 || seat >= len(g.Players) {
		return
	}
	p := g.Players[seat]
	before := g.Phase
	if err := g.Act(seat, action, amount); err != nil {
		if p != nil && !p.Bot {
			r.notifySeatLocked(seat, "操作无效："+err.Error())
		}
		return
	}
	if p != nil {
		r.addLogLocked(p.Name + " " + p.Action)
	}
	r.turnEnd = time.Time{}
	r.botAt = time.Time{}
	r.syncLocked(before)
}

func (r *Room) syncLocked(before engine.Phase) {
	g := r.game
	if g == nil {
		return
	}
	if g.Phase == before {
		return
	}
	switch g.Phase {
	case engine.PhaseFlop:
		r.addLogLocked("翻牌 " + boardText(g.Board))
	case engine.PhaseTurn:
		r.addLogLocked("转牌 " + boardText(g.Board))
	case engine.PhaseRiver:
		r.addLogLocked("河牌 " + boardText(g.Board))
	case engine.PhaseHandOver, engine.PhaseOver:
		r.logResultLocked()
		if g.Phase == engine.PhaseOver {
			r.addLogLocked("比赛结束，赢家：" + g.WinnerName)
		}
	}
}

func (r *Room) logResultLocked() {
	g := r.game
	if g == nil {
		return
	}
	if len(g.Showdown) == 0 {
		for _, p := range g.Players {
			if p.Winner > 0 {
				r.addLogLocked(fmt.Sprintf("%s 收下底池 %d", p.Name, p.Winner))
			}
		}
		return
	}
	for _, s := range g.Showdown {
		var cs []string
		for _, c := range s.Cards {
			cs = append(cs, cardCN(c))
		}
		if s.Won > 0 {
			r.addLogLocked(fmt.Sprintf("%s [%s] %s，赢 %d", s.Name, strings.Join(cs, " "), s.Hand, s.Won))
		} else {
			r.addLogLocked(fmt.Sprintf("%s [%s] %s", s.Name, strings.Join(cs, " "), s.Hand))
		}
	}
}

func (r *Room) addLogLocked(s string) {
	r.log = append(r.log, s)
	if len(r.log) > 80 {
		r.log = r.log[len(r.log)-80:]
	}
}

func (r *Room) notifySeatLocked(seat int, msg string) {
	for _, m := range r.seats {
		if m != nil && m.Seat == seat && m.Client != nil {
			m.Client.sendJSON(map[string]string{"t": "err", "msg": msg})
		}
	}
}

func boardText(board []engine.Card) string {
	var parts []string
	for _, c := range board {
		parts = append(parts, cardCN(c))
	}
	return strings.Join(parts, " ")
}

var suitCN = []string{"♠", "♥", "♦", "♣"}

func cardCN(c engine.Card) string {
	if !c.Valid() {
		return "?"
	}
	return engine.RankName(c.Rank()) + suitCN[c.Suit()]
}

func holeText(p *engine.Player) string {
	return cardCN(p.Hole[0]) + " " + cardCN(p.Hole[1])
}

func (r *Room) botRevealPendingLocked() bool {
	g := r.game
	if g == nil {
		return false
	}
	for _, p := range g.Players {
		if p == nil || (!p.Bot && !p.Managed) {
			continue
		}
		if p.Winner > 0 && !p.Shown && p.Hole[0].Valid() {
			return true
		}
	}
	return false
}

func (r *Room) applyBotRevealsLocked() {
	g := r.game
	if g == nil || g.Phase != engine.PhaseHandOver {
		return
	}
	now := time.Now()
	for _, p := range g.Players {
		if p == nil || (!p.Bot && !p.Managed) {
			continue
		}
		if p.Winner <= 0 || p.Shown || !g.BotWantsReveal(p.Seat) {
			continue
		}
		if g.Reveal(p.Seat) {
			r.addLogLocked(fmt.Sprintf("%s 主动亮牌：%s", p.Name, holeText(p)))
			r.extendPauseLocked(now)
		}
	}
}

// extendPauseLocked 亮牌后结算停留延长 3 秒，每手最多延一次。
func (r *Room) extendPauseLocked(now time.Time) {
	if r.pausePlus {
		return
	}
	r.pausePlus = true
	end := r.handEndAt.Add(3 * time.Second)
	if end.Before(now.Add(3 * time.Second)) {
		end = now.Add(3 * time.Second)
	}
	r.handEndAt = end
}

func newID() string {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// ---------- 连接管理 ----------

func (r *Room) addClient(c *Client) {
	r.mu.Lock()
	r.clients[c] = true
	r.mu.Unlock()
}

func (r *Room) removeClient(c *Client) {
	r.mu.Lock()
	delete(r.clients, c)
	if m := c.member; m != nil && m.Client == c {
		m.Client = nil
		m.Online = false
		if !r.started {
			if m.Seat >= 0 && m.Seat < len(r.seats) && r.seats[m.Seat] == m {
				r.seats[m.Seat] = nil
			}
			m.Seat = -1
			delete(r.ready, m.ID)
			delete(r.members, m.ID)
		}
	}
	if !r.started {
		r.maybeStartLocked()
	}
	r.mu.Unlock()
	c.close()
}

func (r *Room) hello(c *Client, id, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	name = strings.TrimSpace(name)
	if n := []rune(name); len(n) > 10 {
		name = string(n[:10])
	}
	if id != "" {
		if m, ok := r.members[id]; ok {
			m.Client = c
			m.Online = true
			c.member = m
			if name != "" && !r.started {
				m.Name = r.uniqueNameLocked(name, m.ID)
			}
			c.sendJSON(map[string]string{"t": "welcome", "id": m.ID, "name": m.Name})
			return
		}
	}
	if name == "" {
		name = "玩家"
	}
	name = r.uniqueNameLocked(name, "")
	m := &Member{ID: newID(), Name: name, Seat: -1, Client: c, Online: true}
	r.members[m.ID] = m
	c.member = m
	c.sendJSON(map[string]string{"t": "welcome", "id": m.ID, "name": m.Name})
}

func (r *Room) uniqueNameLocked(name, exceptID string) string {
	used := map[string]bool{}
	for id, m := range r.members {
		if id == exceptID {
			continue
		}
		used[m.Name] = true
	}
	if !used[name] {
		return name
	}
	for i := 2; i < 100; i++ {
		cand := fmt.Sprintf("%s%d", name, i)
		if !used[cand] {
			return cand
		}
	}
	return name + newID()[:4]
}

func (r *Room) sit(c *Client, seat int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil {
		return errors.New("请先进入牌桌")
	}
	if r.started {
		return errors.New("比赛已开始，只能旁观")
	}
	if seat < 0 || seat >= engine.MaxSeats {
		return errors.New("座位无效")
	}
	if r.seats[seat] != nil {
		return errors.New("这个位置已经有人了")
	}
	if m.Seat >= 0 && m.Seat < len(r.seats) {
		r.seats[m.Seat] = nil
	}
	m.Seat = seat
	r.seats[seat] = m
	delete(r.ready, m.ID)
	r.addLogLocked(m.Name + " 入座")
	return nil
}

func (r *Room) stand(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil {
		return errors.New("请先进入牌桌")
	}
	if r.started {
		return errors.New("比赛进行中不能离座")
	}
	if m.Seat >= 0 && m.Seat < len(r.seats) && r.seats[m.Seat] == m {
		r.seats[m.Seat] = nil
	}
	delete(r.ready, m.ID)
	m.Seat = -1
	r.maybeStartLocked()
	return nil
}

// toggleReady 切换自己的准备状态；所有已入座的真人全部准备后才真正开局。
func (r *Room) toggleReady(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return errors.New("比赛已经开始")
	}
	m := c.member
	if m == nil || m.Seat < 0 {
		return errors.New("先入座再准备")
	}
	r.ready[m.ID] = !r.ready[m.ID]
	if r.ready[m.ID] {
		r.addLogLocked(m.Name + " 已准备")
	} else {
		r.addLogLocked(m.Name + " 取消准备")
	}
	r.maybeStartLocked()
	return nil
}

func (r *Room) readyStatsLocked() (ready, seated int, all bool) {
	for _, m := range r.seats {
		if m == nil {
			continue
		}
		seated++
		if r.ready[m.ID] {
			ready++
		}
	}
	return ready, seated, seated > 0 && ready == seated
}

func (r *Room) maybeStartLocked() {
	_, seated, all := r.readyStatsLocked()
	if !all {
		return
	}
	r.startLocked(seated)
}

func (r *Room) startLocked(humans int) {
	if r.started || humans <= 0 {
		return
	}
	r.humans = humans

	players := make([]*engine.Player, engine.MaxSeats)
	for seat, m := range r.seats {
		if m != nil {
			players[seat] = &engine.Player{
				ID: m.ID, Name: m.Name, Seat: seat,
				Chips: StartingChips, Status: engine.Active,
			}
		}
	}

	names := append([]string(nil), botNames...)
	mrand.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	bi := 0
	for seat := range players {
		if players[seat] == nil {
			players[seat] = &engine.Player{
				Name: names[bi%len(names)], Bot: true, Seat: seat, Traits: engine.BotTraits(),
				Chips: StartingChips, Status: engine.Active,
			}
			bi++
		}
	}

	r.game = engine.NewGame(players, HandsPerLevel)
	r.started = true
	r.ready = make(map[string]bool)
	r.log = nil
	r.chat = nil
	r.addLogLocked(fmt.Sprintf("比赛开始：%d 名真人 + %d 名电脑，起始筹码 %d", humans, engine.MaxSeats-humans, StartingChips))
	r.startHandLocked()
}

// quitTable 彻底退出本局：当前手弃牌，筹码留在桌上作死钱，座位释放。
func (r *Room) quitTable(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil || m.Seat < 0 {
		return errors.New("你没有入座")
	}
	seat := m.Seat
	delete(r.ready, m.ID)
	if r.started && r.game != nil {
		r.game.LeaveTable(seat)
		r.addLogLocked(m.Name + " 站起来，退出本局")
		if r.game.Phase == engine.PhaseHandOver {
			r.game.CheckEnd()
		}
	}
	if seat >= 0 && seat < len(r.seats) && r.seats[seat] == m {
		r.seats[seat] = nil
	}
	m.Seat = -1
	// 赛后最后一个人也走了，直接把牌桌收回大厅，避免没人能点「再来一局」
	if r.started && r.game != nil && r.game.Phase == engine.PhaseOver && r.seatedHumansLocked() == 0 {
		r.resetToLobbyLocked()
		r.addLogLocked("牌局已结束，回到大厅")
		return nil
	}
	if !r.started {
		r.maybeStartLocked()
	}
	return nil
}

// reveal 人类玩家主动亮牌。
func (r *Room) reveal(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.started || r.game == nil {
		return errors.New("比赛还没开始")
	}
	m := c.member
	if m == nil || m.Seat < 0 {
		return errors.New("你没有入座")
	}
	if !r.game.Reveal(m.Seat) {
		return errors.New("现在不能亮牌")
	}
	p := r.game.Players[m.Seat]
	r.addLogLocked(fmt.Sprintf("%s 主动亮牌：%s", p.Name, holeText(p)))
	r.extendPauseLocked(time.Now())
	return nil
}

func (r *Room) restart(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.started {
		return errors.New("比赛还没开始")
	}
	if r.game != nil && r.game.Phase != engine.PhaseOver {
		return errors.New("比赛还没结束")
	}
	r.resetToLobbyLocked()
	r.addLogLocked("牌桌已重置，可以重新开始")
	return nil
}

func (r *Room) seatedHumansLocked() int {
	n := 0
	for _, m := range r.seats {
		if m != nil {
			n++
		}
	}
	return n
}

func (r *Room) resetToLobbyLocked() {
	r.game = nil
	r.started = false
	r.ready = make(map[string]bool)
	r.bubbles = make(map[int]chatBubble)
	r.log = nil
	r.chat = nil
	r.botAt = time.Time{}
	r.turnEnd = time.Time{}
	r.handEndAt = time.Time{}
}

func (r *Room) setAway(c *Client, away bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil || m.Seat < 0 {
		return errors.New("你没有入座")
	}
	g := r.game
	if g == nil || !r.started {
		return errors.New("比赛还没开始")
	}
	p := g.Players[m.Seat]
	if p == nil {
		return errors.New("座位无效")
	}
	if away {
		if p.Managed {
			return nil
		}
		g.ForceFold(m.Seat)
		p.Managed = true
		r.turnEnd = time.Time{}
		r.botAt = time.Time{}
		r.addLogLocked(m.Name + " 离开牌桌，交由电脑托管")
		return nil
	}
	if !p.Managed {
		return nil
	}
	p.Managed = false
	r.addLogLocked(m.Name + " 回到牌桌")
	return nil
}

func (r *Room) act(c *Client, action string, amount int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil || m.Seat < 0 {
		return errors.New("你没有入座")
	}
	g := r.game
	if g == nil || !r.started {
		return errors.New("比赛还没开始")
	}
	if g.Acting != m.Seat {
		return errors.New("还没轮到你")
	}
	r.actLocked(m.Seat, action, amount)
	return nil
}

func (r *Room) say(c *Client, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := c.member
	if m == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if n := []rune(text); len(n) > 80 {
		text = string(n[:80])
	}
	// 简单限流：同一人 3 秒内最多 4 条
	count := 0
	for i := len(r.chat) - 1; i >= 0 && i >= len(r.chat)-6; i-- {
		if r.chat[i].Name == m.Name {
			count++
		}
	}
	if count >= 4 {
		c.sendJSON(map[string]string{"t": "err", "msg": "说太快了，歇一下"})
		return
	}
	r.chat = append(r.chat, ChatLine{
		Name:      m.Name,
		Text:      text,
		Spectator: m.Seat < 0,
		At:        time.Now().Format("15:04"),
	})
	if len(r.chat) > 60 {
		r.chat = r.chat[len(r.chat)-60:]
	}
	if m.Seat >= 0 {
		r.bubbles[m.Seat] = chatBubble{Text: text, Until: time.Now().Add(8 * time.Second)}
	}
}

func (r *Room) handle(c *Client, m inMsg) {
	switch m.T {
	case "hello":
		r.hello(c, m.ID, m.Name)
	case "sit":
		if err := r.sit(c, m.Seat); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "stand":
		if err := r.stand(c); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "start":
		if err := r.toggleReady(c); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "quit":
		if err := r.quitTable(c); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "restart":
		if err := r.restart(c); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "act":
		if err := r.act(c, m.Action, m.Amount); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "chat":
		r.say(c, m.Text)
	case "reveal":
		if err := r.reveal(c); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "away":
		if err := r.setAway(c, true); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	case "back":
		if err := r.setAway(c, false); err != nil {
			c.sendJSON(map[string]string{"t": "err", "msg": err.Error()})
		}
	}
}

type inMsg struct {
	T      string `json:"t"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Seat   int    `json:"seat"`
	Action string `json:"action"`
	Amount int    `json:"amount"`
	Text   string `json:"text"`
}

// ---------- 状态快照 ----------

type seatView struct {
	Seat   int           `json:"seat"`
	Name   string        `json:"name"`
	Chips  int           `json:"chips"`
	Bet    int           `json:"bet"`
	State  string        `json:"state"`
	Bot    bool          `json:"bot"`
	Away   bool          `json:"away"`
	Action string        `json:"action"`
	Cards  []engine.Card `json:"cards"`
	Winner int           `json:"winner"`
	Shown  bool          `json:"shown"`
	Hand   string        `json:"hand"`
	Bubble string        `json:"bubble"`
	Dealer bool          `json:"dealer"`
	SB     bool          `json:"sb"`
	BB     bool          `json:"bb"`
	Ready  bool          `json:"ready"`
	Me     bool          `json:"me"`
	Online bool          `json:"online"`
}

type stateView struct {
	T            string              `json:"t"`
	Phase        string              `json:"phase"`
	Started      bool                `json:"started"`
	HandNo       int                 `json:"handNo"`
	Level        int                 `json:"level"`
	SB           int                 `json:"sb"`
	BB           int                 `json:"bb"`
	HandsToLevel int                 `json:"handsToLevel"`
	Pot          int                 `json:"pot"`
	CurrentBet   int                 `json:"currentBet"`
	Board        []engine.Card       `json:"board"`
	Acting       int                 `json:"acting"`
	Left         int                 `json:"left"`
	MinRaiseTo   int                 `json:"minRaiseTo"`
	MaxRaiseTo   int                 `json:"maxRaiseTo"`
	CanCheck     bool                `json:"canCheck"`
	CanCall      bool                `json:"canCall"`
	CanRaise     bool                `json:"canRaise"`
	CallAmount   int                 `json:"callAmount"`
	Seats        []seatView          `json:"seats"`
	Showdown     []engine.ShowResult `json:"showdown"`
	Over         bool                `json:"over"`
	Winner       string              `json:"winner"`
	MySeat       int                 `json:"mySeat"`
	MeAway       bool                `json:"meAway"`
	Log          []string            `json:"log"`
	Chat         []ChatLine          `json:"chat"`
	HumanAlive   int                 `json:"humanAlive"`
	HumanTotal   int                 `json:"humanTotal"`
	Alive        int                 `json:"alive"`
	CanStart     bool                `json:"canStart"`
	ReadyCount   int                 `json:"readyCount"`
	SeatedCount  int                 `json:"seatedCount"`
	MeReady      bool                `json:"meReady"`
	TurnSeconds  int                 `json:"turnSeconds"`
}

func (r *Room) snapshotLocked(c *Client) stateView {
	mySeat := -1
	if c.member != nil {
		mySeat = c.member.Seat
	}
	st := stateView{
		T:           "state",
		Phase:       "idle",
		Started:     r.started,
		MySeat:      mySeat,
		Log:         append([]string{}, r.log...),
		Chat:        append([]ChatLine{}, r.chat...),
		TurnSeconds: r.turnSecs,
	}
	g := r.game
	if g == nil {
		st.Seats = make([]seatView, engine.MaxSeats)
		for seat := 0; seat < engine.MaxSeats; seat++ {
			sv := seatView{Seat: seat, State: "empty"}
			if m := r.seats[seat]; m != nil {
				sv.Name = m.Name
				sv.State = "seated"
				sv.Online = m.Online
				sv.Me = seat == mySeat
				sv.Ready = r.ready[m.ID]
				st.HumanTotal++
			}
			st.Seats[seat] = sv
		}
		st.ReadyCount, st.SeatedCount, st.CanStart = r.readyStatsLocked()
		if c.member != nil {
			st.MeReady = r.ready[c.member.ID]
		}
		return st
	}

	st.Phase = string(g.Phase)
	st.HandNo = g.HandNo
	st.Level = g.Level
	st.SB = g.SmallBlind
	st.BB = g.BigBlind
	st.HandsToLevel = g.HandsPerLevel - g.HandsInLevel
	if st.HandsToLevel < 0 {
		st.HandsToLevel = 0
	}
	st.Pot = g.PotTotal()
	st.CurrentBet = g.CurrentBet
	st.Board = append([]engine.Card{}, g.Board...)
	st.Acting = g.Acting
	st.Showdown = g.Showdown
	st.Over = g.Over
	st.Winner = g.WinnerName
	st.Alive = g.AliveCount()
	st.HumanAlive = g.HumanAlive()

	if mySeat >= 0 && g.Players[mySeat] != nil {
		st.MeAway = g.Players[mySeat].Managed
	}
	if mySeat >= 0 && mySeat == g.Acting {
		l := g.Legal(mySeat)
		st.CanCheck = l.CanCheck
		st.CanCall = l.CanCall
		st.CanRaise = l.CanRaise
		st.CallAmount = l.CallAmount
		st.MinRaiseTo = l.MinRaiseTo
		st.MaxRaiseTo = l.MaxRaiseTo
	}
	if mySeat >= 0 && !r.turnEnd.IsZero() && g.Acting == mySeat {
		left := int(time.Until(r.turnEnd).Seconds())
		if left < 0 {
			left = 0
		}
		st.Left = left
	}

	st.Seats = make([]seatView, engine.MaxSeats)
	for seat := 0; seat < engine.MaxSeats; seat++ {
		p := g.Players[seat]
		sv := seatView{Seat: seat}
		if p != nil {
			sv.Name = p.Name
			sv.Chips = p.Chips
			sv.Bet = p.Bet
			sv.State = p.Status.String()
			sv.Bot = p.Bot
			sv.Away = p.Managed
			sv.Action = p.Action
			sv.Winner = p.Winner
			sv.Shown = p.Shown
			sv.Hand = p.Hand
			sv.Dealer = seat == g.Dealer
			sv.SB = seat == g.SBSeat
			sv.BB = seat == g.BBSeat
			sv.Me = seat == mySeat
			if p.Bot {
				sv.Online = true
			} else if m, ok := r.members[p.ID]; ok {
				sv.Online = m.Online
			}
			show := p.Shown || seat == mySeat
			if show && p.Hole[0].Valid() {
				sv.Cards = []engine.Card{p.Hole[0], p.Hole[1]}
			}
			if b, ok := r.bubbles[seat]; ok {
				if time.Now().Before(b.Until) {
					sv.Bubble = b.Text
				} else {
					delete(r.bubbles, seat)
				}
			}
		} else {
			sv.State = "empty"
		}
		st.Seats[seat] = sv
	}
	return st
}

func (r *Room) broadcast() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.clients) == 0 {
		return
	}
	for c := range r.clients {
		c.sendJSON(r.snapshotLocked(c))
	}
}
