package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Date represents a calendar date (YYYY-MM-DD) without time or timezone drift.
type Date struct {
	year  int
	month int
	day   int
}

const (
	dateStringLen     = 10
	dateYearEnd       = 4
	dateMonthStart    = 5
	dateMonthEnd      = 7
	dateDayStart      = 8
	dateMinYear       = 1
	dateMaxYear       = 9999
	dateMinMonth      = 1
	dateMaxMonth      = 12
	dateMinDay        = 1
	dateLeapDiv4      = 4
	dateLeapDiv100    = 100
	dateLeapDiv400    = 400
	dateTwoDigits     = 2
	dateFourDigits    = 4
	monthFeb          = 2
	monthApr          = 4
	monthJun          = 6
	monthSep          = 9
	monthNov          = 11
	daysInFebNormal   = 28
	daysInFebLeap     = 29
	daysInShortMon    = 30
	daysInLongMon     = 31
	dateSortYearMult  = 10000
	dateSortMonthMult = 100
)

// ParseDate parses a strict ISO-8601 calendar date string in YYYY-MM-DD format.
func ParseDate(raw string) (Date, error) {
	if len(raw) != dateStringLen || raw[dateYearEnd] != '-' || raw[dateMonthEnd] != '-' {
		return Date{}, fmt.Errorf("date %q must be YYYY-MM-DD: %w", raw, ErrInvalidDate)
	}

	year, err := parseFixedInt(raw[:dateYearEnd])
	if err != nil {
		return Date{}, err
	}

	month, err := parseFixedInt(raw[dateMonthStart:dateMonthEnd])
	if err != nil {
		return Date{}, err
	}

	day, err := parseFixedInt(raw[dateDayStart:])
	if err != nil {
		return Date{}, err
	}

	if year < dateMinYear || year > dateMaxYear || month < dateMinMonth || month > dateMaxMonth {
		return Date{}, fmt.Errorf("date %q out of range: %w", raw, ErrInvalidDate)
	}

	if day < dateMinDay || day > daysInMonth(year, month) {
		return Date{}, fmt.Errorf("day out of range in %q: %w", raw, ErrInvalidDate)
	}

	return Date{year: year, month: month, day: day}, nil
}

// String formats the date as YYYY-MM-DD, or empty string for the zero Date.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}

	var b strings.Builder

	b.Grow(dateStringLen)
	writeZeroPadded(&b, d.year, dateFourDigits)
	b.WriteByte('-')
	writeZeroPadded(&b, d.month, dateTwoDigits)
	b.WriteByte('-')
	writeZeroPadded(&b, d.day, dateTwoDigits)

	return b.String()
}

// IsZero reports whether the Date is the uninitialized zero value.
func (d Date) IsZero() bool {
	return d.year == 0 && d.month == 0 && d.day == 0
}

// Before reports whether d is strictly earlier than other.
func (d Date) Before(other Date) bool {
	return d.sortKey() < other.sortKey()
}

func (d Date) sortKey() int {
	return d.year*dateSortYearMult + d.month*dateSortMonthMult + d.day
}

// After reports whether d is strictly later than other.
func (d Date) After(other Date) bool {
	return other.Before(d)
}

// NextDay returns the calendar date immediately following d, or the zero Date
// when d is zero.
func (d Date) NextDay() Date {
	if d.IsZero() {
		return Date{year: 0, month: 0, day: 0}
	}

	if d.day < daysInMonth(d.year, d.month) {
		return Date{year: d.year, month: d.month, day: d.day + 1}
	}

	if d.month < dateMaxMonth {
		return Date{year: d.year, month: d.month + 1, day: dateMinDay}
	}

	return Date{year: d.year + 1, month: dateMinMonth, day: dateMinDay}
}

// Year returns the calendar year component.
func (d Date) Year() int {
	return d.year
}

// Month returns the calendar month component (1-12).
func (d Date) Month() int {
	return d.month
}

// Day returns the day-of-month component (1-31).
func (d Date) Day() int {
	return d.day
}

func parseFixedInt(s string) (int, error) {
	val := 0

	for i := range len(s) {
		ch := s[i]
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("non-digit %q: %w", ch, ErrInvalidDate)
		}

		val = val*moneyBase + int(ch-'0')
	}

	return val, nil
}

func daysInMonth(year, month int) int {
	switch month {
	case monthFeb:
		if isLeapYear(year) {
			return daysInFebLeap
		}

		return daysInFebNormal
	case monthApr, monthJun, monthSep, monthNov:
		return daysInShortMon
	default:
		return daysInLongMon
	}
}

func isLeapYear(year int) bool {
	if year%dateLeapDiv400 == 0 {
		return true
	}

	if year%dateLeapDiv100 == 0 {
		return false
	}

	return year%dateLeapDiv4 == 0
}

func writeZeroPadded(b *strings.Builder, val, width int) {
	s := strconv.Itoa(val)
	for range width - len(s) {
		b.WriteByte('0')
	}

	b.WriteString(s)
}
