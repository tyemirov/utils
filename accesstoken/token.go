// Package accesstoken generates eight-character lowercase base36 access tokens
// and checks their syntax.
package accesstoken

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
)

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

// Length is the number of lowercase base36 characters in an access token.
const Length = 8

// Generate draws a uniformly random token from randomness.
// Use crypto/rand.Reader to issue tokens.
func Generate(randomness io.Reader) (string, error) {
	limit := big.NewInt(int64(len(alphabet)))
	var characters [Length]byte
	for index := range characters {
		draw, err := rand.Int(randomness, limit)
		if err != nil {
			return "", fmt.Errorf("generating access token: %w", err)
		}
		characters[index] = alphabet[draw.Int64()]
	}
	return string(characters[:]), nil
}

// Valid reports whether token consists of exactly eight lowercase ASCII base36 characters.
func Valid(token string) bool {
	if len(token) != Length {
		return false
	}
	for index := range len(token) {
		character := token[index]
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'z') {
			return false
		}
	}
	return true
}
