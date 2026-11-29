package model

import (
	"bytes"
	"crypto/rand"
	"errors"
	"sync"
	"testing"
	"time"
)

const sequenceLength = 1000

func TestGeneratorNext(t *testing.T) {
	t.Run("generated ULIDs are valid", func(t *testing.T) {
		gen := NewGenerator()
		for range sequenceLength {
			id, err := gen.Next()
			if err != nil {
				t.Fatalf("Next() error = %v", err)
			}
			if _, err := ParseULID(string(id)); err != nil {
				t.Fatalf("ParseULID(%q) error = %v", id, err)
			}
		}
	})

	t.Run("encoding matches the reference values", func(t *testing.T) {
		cases := []struct {
			name   string
			millis int64
			random []byte
			want   ULID
		}{
			{"zero", 0, make([]byte, 10), "00000000000000000000000000"},
			{"mixed", 0x0123456789AB, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, "014D2PF2DB041061050R3GG28A"},
			{"maximum", ulidMaxTime, bytes.Repeat([]byte{0xFF}, 10), "7ZZZZZZZZZZZZZZZZZZZZZZZZZ"},
		}
		for _, testCase := range cases {
			gen := &Generator{now: fixedClock(testCase.millis), random: bytes.NewReader(testCase.random)}
			got, err := gen.Next()
			if err != nil {
				t.Fatalf("%s: Next() error = %v", testCase.name, err)
			}
			if got != testCase.want {
				t.Errorf("%s: Next() = %q, want %q", testCase.name, got, testCase.want)
			}
		}
	})

	t.Run("the time component encodes the milliseconds", func(t *testing.T) {
		gen := &Generator{now: fixedClock(1469918176385), random: rand.Reader}
		id, err := gen.Next()
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		if got := string(id[:10]); got != "01ARYZ6S41" {
			t.Errorf("time component = %q, want %q", got, "01ARYZ6S41")
		}
	})

	t.Run("ULIDs within one millisecond sort in generation order", func(t *testing.T) {
		gen := &Generator{now: fixedClock(1000), random: rand.Reader}
		assertSorted(t, generate(t, gen, sequenceLength))
	})

	t.Run("ULIDs sort in generation order while the clock advances", func(t *testing.T) {
		millis := int64(1000)
		clock := func() time.Time {
			millis++
			return time.UnixMilli(millis)
		}
		gen := &Generator{now: clock, random: rand.Reader}
		assertSorted(t, generate(t, gen, sequenceLength))
	})

	t.Run("ULIDs sort in generation order when the clock goes backwards", func(t *testing.T) {
		millis := int64(1000)
		clock := func() time.Time {
			millis--
			return time.UnixMilli(millis)
		}
		gen := &Generator{now: clock, random: rand.Reader}
		assertSorted(t, generate(t, gen, sequenceLength))
	})

	t.Run("an exhausted random component is reported", func(t *testing.T) {
		gen := &Generator{now: fixedClock(1000), random: bytes.NewReader(bytes.Repeat([]byte{0xFF}, 10))}
		if _, err := gen.Next(); err != nil {
			t.Fatalf("first Next() error = %v", err)
		}
		for range 2 {
			if _, err := gen.Next(); !errors.Is(err, ErrULIDOverflow) {
				t.Fatalf("Next() error = %v, want %v", err, ErrULIDOverflow)
			}
		}
	})

	t.Run("a clock outside the ULID range is reported", func(t *testing.T) {
		gen := &Generator{now: fixedClock(-1), random: rand.Reader}
		if _, err := gen.Next(); err == nil {
			t.Fatal("Next() error = nil, want an error")
		}
	})

	t.Run("concurrent generation yields unique ULIDs", func(t *testing.T) {
		const goroutineCount = 20
		gen := NewGenerator()
		results := make([][]ULID, goroutineCount)
		var done sync.WaitGroup
		for idx := range goroutineCount {
			done.Add(1)
			go func() {
				defer done.Done()
				for range sequenceLength {
					id, err := gen.Next()
					if err != nil {
						t.Errorf("Next() error = %v", err)
						return
					}
					results[idx] = append(results[idx], id)
				}
			}()
		}
		done.Wait()
		seen := make(map[ULID]bool)
		for _, ids := range results {
			for _, id := range ids {
				if seen[id] {
					t.Fatalf("duplicate ULID %q", id)
				}
				seen[id] = true
			}
		}
	})
}

func TestParseULID(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		valid bool
	}{
		{"a valid ULID is accepted", "01ARYZ6S41TSV4RRFFQ69G5FAV", true},
		{"an empty text is rejected", "", false},
		{"a too short text is rejected", "01ARYZ6S41TSV4RRFFQ69G5FA", false},
		{"a too long text is rejected", "01ARYZ6S41TSV4RRFFQ69G5FAVX", false},
		{"lower case characters are rejected", "01aryz6s41tsv4rrffq69g5fav", false},
		{"the character I is rejected", "01ARYZ6S41TSV4RRFFQ69G5FAI", false},
		{"the character L is rejected", "01ARYZ6S41TSV4RRFFQ69G5FAL", false},
		{"the character O is rejected", "01ARYZ6S41TSV4RRFFQ69G5FAO", false},
		{"the character U is rejected", "01ARYZ6S41TSV4RRFFQ69G5FAU", false},
		{"punctuation is rejected", "01ARYZ6S41TSV4RRFFQ69G5FA-", false},
		{"non-ASCII characters are rejected", "01ARYZ6S41TSV4RRFFQ69G5FÄ", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			id, err := ParseULID(testCase.text)
			if testCase.valid {
				if err != nil || string(id) != testCase.text {
					t.Errorf("ParseULID(%q) = %q, %v, want %q, nil", testCase.text, id, err, testCase.text)
				}
				return
			}
			if !errors.Is(err, ErrInvalidULID) {
				t.Errorf("ParseULID(%q) error = %v, want %v", testCase.text, err, ErrInvalidULID)
			}
		})
	}
}

func fixedClock(millis int64) func() time.Time {
	return func() time.Time {
		return time.UnixMilli(millis)
	}
}

func generate(t *testing.T, gen *Generator, count int) []ULID {
	t.Helper()
	ids := make([]ULID, 0, count)
	for range count {
		id, err := gen.Next()
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

func assertSorted(t *testing.T, ids []ULID) {
	t.Helper()
	for idx := 1; idx < len(ids); idx++ {
		if ids[idx-1] >= ids[idx] {
			t.Fatalf("ULID %d (%q) does not sort after ULID %d (%q)", idx, ids[idx], idx-1, ids[idx-1])
		}
	}
}
