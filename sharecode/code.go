// Package sharecode generates and validates unlisted share codes.
package sharecode

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
)

const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

// Length is the number of lowercase base36 characters in a share code.
const Length = 8

// Generate draws a uniformly random share code from randomness.
// Use crypto/rand.Reader to issue codes.
func Generate(randomness io.Reader) (string, error) {
	limit := big.NewInt(int64(len(alphabet)))
	var characters [Length]byte
	for index := range characters {
		draw, err := rand.Int(randomness, limit)
		if err != nil {
			return "", fmt.Errorf("generating share code: %w", err)
		}
		characters[index] = alphabet[draw.Int64()]
	}
	return string(characters[:]), nil
}

// Valid reports whether code consists of exactly eight lowercase ASCII base36 characters.
func Valid(code string) bool {
	if len(code) != Length {
		return false
	}
	for index := range len(code) {
		character := code[index]
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'z') {
			return false
		}
	}
	return true
}
