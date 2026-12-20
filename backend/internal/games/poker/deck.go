package poker

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

const rngNonceBytes = 32

type rankSpec struct {
	label string
	value int
}

var (
	suits = [4]string{"S", "H", "D", "C"}
	ranks = []rankSpec{
		{"2", 2}, {"3", 3}, {"4", 4}, {"5", 5},
		{"6", 6}, {"7", 7}, {"8", 8}, {"9", 9},
		{"10", 10}, {"J", 11}, {"Q", 12}, {"K", 13}, {"A", 14},
	}
)

type card struct {
	code    string
	suit    string
	rankVal int
}

func newShuffledDeck() ([]card, error) {
	deck := make([]card, 0, len(suits)*len(ranks))
	for _, suit := range suits {
		for _, r := range ranks {
			deck = append(deck, card{
				code:    r.label + suit,
				suit:    suit,
				rankVal: r.value,
			})
		}
	}

	for i := len(deck) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, fmt.Errorf("shuffle deck: %w", err)
		}
		j := int(jBig.Int64())
		deck[i], deck[j] = deck[j], deck[i]
	}

	return deck, nil
}

func newShuffledDeckWithCommitment() ([]card, string, string, error) {
	deck, err := newShuffledDeck()
	if err != nil {
		return nil, "", "", err
	}

	seed, hash, err := generateDeckCommitment(deck)
	if err != nil {
		return nil, "", "", err
	}
	return deck, seed, hash, nil
}

func generateDeckCommitment(deck []card) (string, string, error) {
	nonce := make([]byte, rngNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", "", fmt.Errorf("generate rng nonce: %w", err)
	}
	seed := hex.EncodeToString(nonce) + ":" + strings.Join(cardsToCodes(deck), ",")
	sum := sha256.Sum256([]byte(seed))
	return seed, hex.EncodeToString(sum[:]), nil
}

func cardsToCodes(cards []card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.code
	}
	return out
}

func parseCardCode(code string) (card, bool) {
	trimmed := strings.ToUpper(strings.TrimSpace(code))
	if len(trimmed) < 2 {
		return card{}, false
	}
	suit := trimmed[len(trimmed)-1:]
	validSuit := false
	for _, s := range suits {
		if s == suit {
			validSuit = true
			break
		}
	}
	if !validSuit {
		return card{}, false
	}

	rankLabel := trimmed[:len(trimmed)-1]
	for _, r := range ranks {
		if r.label == rankLabel {
			return card{
				code:    r.label + suit,
				suit:    suit,
				rankVal: r.value,
			}, true
		}
	}
	return card{}, false
}

func parseCardCodes(codes []string) []card {
	out := make([]card, 0, len(codes))
	for _, code := range codes {
		if c, ok := parseCardCode(code); ok {
			out = append(out, c)
		}
	}
	return out
}
