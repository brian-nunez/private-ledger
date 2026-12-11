package domain

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Money represents an exact monetary amount in integer minor units (cents).
type Money int64

const (
	moneyBase           = 10
	moneyCentsPerUnit   = 100
	moneyMaxFracDigits  = 2
	moneySignBitShift   = 63
	moneyMinMagnitude   = uint64(1) << moneySignBitShift
	moneySingleFracMult = 10
)

// ParseMoney parses an exact decimal string with optional leading '-' and up
// to two fractional digits into integer cents.
func ParseMoney(raw string) (Money, error) {
	return parseScaledDecimal(raw, moneyMaxFracDigits, ErrInvalidMoney)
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
	mask := m >> moneySignBitShift

	return (m ^ mask) - mask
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

	if strings.Contains(fracPart, ".") {
		return "", "", fmt.Errorf("multiple decimal points in %q: %w", s, sentinel)
	}

	if len(fracPart) > maxFrac {
		return "", "", fmt.Errorf("too many fractional digits in %q: %w", s, sentinel)
	}

	return intPart, fracPart, nil
}

func parseScaledDecimal(raw string, maxFrac int, sentinel error) (Money, error) {
	if raw == "" {
		return 0, fmt.Errorf("empty string: %w", sentinel)
	}

	negative := false
	s := raw

	if s[0] == '-' {
		negative = true
		s = s[1:]
	}

	intPart, fracPart, err := splitDecimal(s, maxFrac, sentinel)
	if err != nil {
		return 0, err
	}

	maxMag := uint64(math.MaxInt64)
	if negative {
		maxMag = moneyMinMagnitude
	}

	var mag uint64

	for i := range len(intPart) {
		mag, err = appendDigitByte(mag, intPart[i], maxMag, sentinel)
		if err != nil {
			return 0, err
		}
	}

	for i := range maxFrac {
		ch := byte('0')
		if i < len(fracPart) {
			ch = fracPart[i]
		}

		mag, err = appendDigitByte(mag, ch, maxMag, sentinel)
		if err != nil {
			return 0, err
		}
	}

	if negative {
		if mag == moneyMinMagnitude {
			return Money(math.MinInt64), nil
		}

		return -Money(mag), nil
	}

	return Money(mag), nil
}

func appendDigitByte(mag uint64, ch byte, maxMag uint64, sentinel error) (uint64, error) {
	if ch < '0' || ch > '9' {
		return 0, fmt.Errorf("non-digit %q: %w", ch, sentinel)
	}

	digit := uint64(ch - '0')
	if mag > (maxMag-digit)/moneyBase {
		return 0, fmt.Errorf("integer overflow: %w", sentinel)
	}

	return mag*moneyBase + digit, nil
}

// NetMoney subtracts deductions exactly, reporting whether the result fits Money.
func NetMoney(gross Money, deductions ...Money) (Money, bool) {
	exact := big.NewInt(int64(gross))
	for _, amount := range deductions {
		exact.Sub(exact, big.NewInt(int64(amount)))
	}

	if !exact.IsInt64() {
		return 0, false
	}

	return Money(exact.Int64()), true
}
