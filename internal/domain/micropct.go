package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MicroPct represents an exact percentage rate in 1/10000 of a percent
// (for example, 4.25% is 42500 and 0.005% is 50).
type MicroPct int64

const (
	microPctScale         = 10000
	microPctMaxFracDigits = 4
	microPctMinFracDigits = 2
)

// ParseMicroPct parses an exact decimal percentage string with optional leading
// '-' and up to four fractional digits into MicroPct units.
func ParseMicroPct(raw string) (MicroPct, error) {
	if raw == "" {
		return 0, fmt.Errorf("empty string: %w", ErrInvalidRate)
	}

	negative := false
	s := raw

	if s[0] == '-' {
		negative = true
		s = s[1:]
	}

	intPart, fracPart, err := splitDecimal(s, microPctMaxFracDigits, ErrInvalidRate)
	if err != nil {
		return 0, err
	}

	whole, err := parseUnsignedDigits(intPart, ErrInvalidRate)
	if err != nil {
		return 0, err
	}

	frac, err := parseScaledFraction(fracPart, microPctMaxFracDigits, ErrInvalidRate)
	if err != nil {
		return 0, err
	}

	combined, err := combineScaled(negative, whole, frac, microPctScale, ErrInvalidRate)
	if err != nil {
		return 0, err
	}

	return MicroPct(combined), nil
}

// Format renders the rate as an exact decimal percentage string with between
// two and four fractional digits.
func (p MicroPct) Format() string {
	var mag uint64

	negative := p < 0
	if negative {
		if p == math.MinInt64 {
			mag = moneyMinMagnitude
		} else {
			mag = uint64(-p)
		}
	} else {
		mag = uint64(p)
	}

	whole := mag / microPctScale
	frac := mag % microPctScale

	fracStr := strconv.FormatUint(frac, moneyBase)
	if len(fracStr) < microPctMaxFracDigits {
		fracStr = strings.Repeat("0", microPctMaxFracDigits-len(fracStr)) + fracStr
	}

	for len(fracStr) > microPctMinFracDigits && fracStr[len(fracStr)-1] == '0' {
		fracStr = fracStr[:len(fracStr)-1]
	}

	var b strings.Builder

	if negative {
		b.WriteByte('-')
	}

	b.WriteString(strconv.FormatUint(whole, moneyBase))
	b.WriteByte('.')
	b.WriteString(fracStr)

	return b.String()
}

// String implements fmt.Stringer using Format.
func (p MicroPct) String() string {
	return p.Format()
}
