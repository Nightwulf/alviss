// Package model contains the elements of a workspace and their identifiers.
package model

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

const (
	ulidLength   = 26
	ulidAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	ulidMaxTime  = 1<<48 - 1
)

var (
	// ErrInvalidULID reports text that is not a valid ULID.
	ErrInvalidULID = errors.New("invalid ULID")
	// ErrULIDOverflow reports that no further ULID can be generated within
	// the current millisecond.
	ErrULIDOverflow = errors.New("ULID random component exhausted")

	defaultGenerator = NewGenerator()
)

// ULID is an identifier in its textual form: 26 characters of upper case
// Crockford Base32, as defined by the ulid rule of SPECS Appendix B.
type ULID string

// Generator creates ULIDs that sort in generation order. It is safe for
// concurrent use.
type Generator struct {
	mutex      sync.Mutex
	now        func() time.Time
	random     io.Reader
	generated  bool
	lastMillis uint64
	lastRandom [10]byte
}

// NewGenerator returns a generator that uses the system clock and a
// cryptographically secure random source.
func NewGenerator() *Generator {
	return &Generator{now: time.Now, random: rand.Reader}
}

// Next returns a new ULID. If the clock has not advanced since the previous
// ULID, or has gone backwards, Next increments the random component of the
// previous ULID, so that ULIDs sort in generation order. If the random
// component cannot be incremented any further, Next returns ErrULIDOverflow.
func (gen *Generator) Next() (ULID, error) {
	gen.mutex.Lock()
	defer gen.mutex.Unlock()
	millis := gen.now().UnixMilli()
	if millis < 0 || millis > ulidMaxTime {
		return "", fmt.Errorf("model: clock time %d ms is outside the ULID range", millis)
	}
	if gen.generated && uint64(millis) <= gen.lastMillis {
		next, ok := increment(gen.lastRandom)
		if !ok {
			return "", ErrULIDOverflow
		}
		gen.lastRandom = next
		return encode(gen.lastMillis, gen.lastRandom), nil
	}
	if _, err := io.ReadFull(gen.random, gen.lastRandom[:]); err != nil {
		return "", fmt.Errorf("model: reading random bytes: %w", err)
	}
	gen.generated = true
	gen.lastMillis = uint64(millis)
	return encode(gen.lastMillis, gen.lastRandom), nil
}

// NewULID returns a new ULID from a generator shared by the whole program.
func NewULID() (ULID, error) {
	return defaultGenerator.Next()
}

// ParseULID returns text as ULID if it is valid according to the ulid rule of
// SPECS Appendix B. Otherwise it returns an error wrapping ErrInvalidULID that
// names the cause.
func ParseULID(text string) (ULID, error) {
	for offset, char := range text {
		if char > 0x7F || !isULIDChar(byte(char)) {
			return "", fmt.Errorf("%w: invalid character %q at offset %d", ErrInvalidULID, char, offset)
		}
	}
	if len(text) != ulidLength {
		return "", fmt.Errorf("%w: length is %d, want %d", ErrInvalidULID, len(text), ulidLength)
	}
	return ULID(text), nil
}

func isULIDChar(char byte) bool {
	for idx := range len(ulidAlphabet) {
		if ulidAlphabet[idx] == char {
			return true
		}
	}
	return false
}

func encode(millis uint64, random [10]byte) ULID {
	var value [16]byte
	for idx := range 6 {
		value[idx] = byte(millis >> (8 * (5 - idx)))
	}
	copy(value[6:], random[:])
	var text [ulidLength]byte
	for idx := range ulidLength {
		text[idx] = ulidAlphabet[bitsAt(value, uint(5*(ulidLength-1-idx)))]
	}
	return ULID(text[:])
}

// bitsAt returns the five bits of value starting at bit shift, counted from
// the least significant bit. Bits beyond the 128 bits of value are zero.
func bitsAt(value [16]byte, shift uint) byte {
	var result byte
	for bit := range uint(5) {
		position := shift + bit
		if position >= 128 {
			break
		}
		if value[15-position/8]>>(position%8)&1 == 1 {
			result |= 1 << bit
		}
	}
	return result
}

func increment(random [10]byte) ([10]byte, bool) {
	for idx := len(random) - 1; idx >= 0; idx-- {
		random[idx]++
		if random[idx] != 0 {
			return random, true
		}
	}
	return random, false
}
