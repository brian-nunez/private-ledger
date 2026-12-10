package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Money represents an exact monetary amount in integer minor units (cents).
type Money int64

const (
	moneyBase           = 10
	moneyCentsPerUnit   = 100
	moneyMaxFracDigits  = 2
	moneyMinMagnitude   = uint64(math.MaxInt64) + 1
	moneySingleFracMult = 10
)

// ParseMoney parses an exact decimal string with optional leading '-' and up
// to two fractional digits into integer cents.
func ParseMoney(raw string) (Money, error) {
	if raw == "" {
		return 0, fmt.Errorf("empty string: %w", ErrInvalidMoney)
	}

	negative := false
	s := raw

	if s[0] == '-' {
		negative = true
		s = s[1:]
	}

	intPart, fracPart, err := splitDecimal(s, moneyMaxFracDigits, ErrInvalidMoney)
	if err != nil {
		return 0, err
	}

	whole, err := parseUnsignedDigits(intPart, ErrInvalidMoney)
	if err != nil {
		return 0, err
	}

	frac, err := parseScaledFraction(fracPart, moneyMaxFracDigits, ErrInvalidMoney)
	if err != nil {
		return 0, err
	}

	return combineScaled(negative, whole, frac, moneyCentsPerUnit, ErrInvalidMoney)
}

// Format renders the monetary amount as an exact decimal string with two
// fractional digits.
func (m Money) Format() string {
	var mag uint64

	negative := m < 0
	if negative {
		if m == math.MinInt64 {
			mag = moneyMinMagnitude
		} else {
			mag = uint64(-m)
		}
	} else {
		mag = uint64(m)
	}

	whole := mag / moneyCentsPerUnit
	cents := mag % moneyCentsPerUnit

	var b strings.Builder

	if negative {
		b.WriteByte('-')
	}

	b.WriteString(strconv.FormatUint(whole, moneyBase))
	b.WriteByte('.')

	if cents < moneySingleFracMult {
		b.WriteByte('0')
	}

	b.WriteString(strconv.FormatUint(cents, moneyBase))

	return b.String()
}

// String implements fmt.Stringer using Format.
func (m Money) String() string {
	return m.Format()
}

// Abs returns the non-negative magnitude of the monetary amount.
func (m Money) Abs() Money {
	if m < 0 {
		return -m
	}

	return m
}

func splitDecimal(s string, maxFrac int, sentinel error) (string, string, error) {
	if s == "" {
		return "", "", fmt.Errorf("missing digits: %w", sentinel)
	}

	before, after, ok := strings.Cut(s, ".")
	if !ok {
		return s, "", nil
	}

	intPart := before
	fracPart := after

	if intPart == "" || fracPart == "" {
		return "", "", fmt.Errorf("incomplete decimal %q: %w", s, sentinel)
	}

	if strings.IndexByte(fracPart, '.') >= 0 {
		return "", "", fmt.Errorf("multiple decimal points in %q: %w", s, sentinel)
	}

	if len(fracPart) > maxFrac {
		return "", "", fmt.Errorf("too many fractional digits in %q: %w", s, sentinel)
	}

	return intPart, fracPart, nil
}

func parseUnsignedDigits(s string, sentinel error) (uint64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty digits: %w", sentinel)
	}

	var val uint64

	for i := range len(s) {
		ch := s[i]
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("non-digit %q: %w", ch, sentinel)
		}

		digit := uint64(ch - '0')
		if val > (math.MaxUint64-digit)/moneyBase {
			return 0, fmt.Errorf("integer overflow: %w", sentinel)
		}

		val = val*moneyBase + digit
	}

	return val, nil
}

func parseScaledFraction(frac string, width int, sentinel error) (uint64, error) {
	if frac == "" {
		return 0, nil
	}

	val, err := parseUnsignedDigits(frac, sentinel)
	if err != nil {
		return 0, err
	}

	for range width - len(frac) {
		val *= moneyBase
	}

	return val, nil
}

func combineScaled(
	negative bool,
	whole uint64,
	frac uint64,
	scale uint64,
	sentinel error,
) (Money, error) {
	if whole > (math.MaxUint64-frac)/scale {
		return 0, fmt.Errorf("scaled overflow: %w", sentinel)
	}

	mag := whole*scale + frac
	if mag == 0 {
		return 0, nil
	}

	if negative {
		if mag == moneyMinMagnitude {
			return Money(math.MinInt64), nil
		}

		if mag > math.MaxInt64 {
			return 0, fmt.Errorf("negative overflow: %w", sentinel)
		}

		return -Money(mag), nil
	}

	if mag > math.MaxInt64 {
		return 0, fmt.Errorf("positive overflow: %w", sentinel)
	}

	return Money(mag), nil
}
