package engine

import (
	"encoding/json"
	"math/rand"
	"strings"
)

// Card 用一个字节表示：高 4 位花色，低 4 位点数（2..14）。零值无效。
type Card uint8

const (
	SuitSpade   = 0
	SuitHeart   = 1
	SuitDiamond = 2
	SuitClub    = 3
)

var rankText = [15]string{"", "", "2", "3", "4", "5", "6", "7", "8", "9", "T", "J", "Q", "K", "A"}
var suitText = [4]string{"s", "h", "d", "c"}

// NewCard 构造一张牌，rank 取 2..14。
func NewCard(suit, rank int) Card { return Card(suit<<4 | rank) }

func (c Card) Suit() int { return int(c) >> 4 }
func (c Card) Rank() int { return int(c) & 0x0f }

func (c Card) Valid() bool {
	r := c.Rank()
	return r >= 2 && r <= 14 && c.Suit() >= 0 && c.Suit() <= 3
}

// String 返回形如 "As" / "Th" 的紧凑表示，前端负责换成花色图形。
func (c Card) String() string {
	if !c.Valid() {
		return ""
	}
	return rankText[c.Rank()] + suitText[c.Suit()]
}

// MarshalJSON 让牌直接序列化成 "As" 这样的字符串。
func (c Card) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

// UnmarshalJSON 支持 "As" 或 "" 反序列化（测试用）。
func (c *Card) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*c = ParseCard(s)
	return nil
}

// ParseCard 解析 "As"/"Th" 形式的牌，失败返回 0。
func ParseCard(s string) Card {
	if len(s) != 2 {
		return 0
	}
	rank := 0
	for r := 2; r <= 14; r++ {
		if rankText[r] == strings.ToUpper(s[:1]) {
			rank = r
			break
		}
	}
	if rank == 0 {
		return 0
	}
	for su := 0; su < 4; su++ {
		if suitText[su] == strings.ToLower(s[1:]) {
			return NewCard(su, rank)
		}
	}
	return 0
}

// NewDeck 返回一副按顺序排列的 52 张牌。
func NewDeck() []Card {
	deck := make([]Card, 0, 52)
	for su := 0; su < 4; su++ {
		for r := 2; r <= 14; r++ {
			deck = append(deck, NewCard(su, r))
		}
	}
	return deck
}

// Shuffle 原地洗牌。
func Shuffle(deck []Card, r *rand.Rand) {
	r.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
}

// RankName 点数中文/字母名，用于牌型描述。
func RankName(rank int) string {
	if rank == 14 {
		return "A"
	}
	if rank == 13 {
		return "K"
	}
	if rank == 12 {
		return "Q"
	}
	if rank == 11 {
		return "J"
	}
	if rank >= 2 && rank <= 10 {
		return rankText[rank]
	}
	return "?"
}
