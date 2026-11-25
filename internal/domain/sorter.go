package domain

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SortField defines the attribute to sort items by.
type SortField string

const (
	SortByName       SortField = "name"
	SortByModTime    SortField = "mod_time"
	SortByCreateTime SortField = "create_time"
	SortBySize       SortField = "size"
	SortByKind       SortField = "kind"
)

// SortDirection defines sorting order.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// SortOptions specifies sorting preferences.
type SortOptions struct {
	Field     SortField
	Direction SortDirection
}

// SortFiles sorts a slice of FileInfo adhering to macOS Finder rules.
func SortFiles(items []FileInfo, opts SortOptions) {
	if len(items) <= 1 {
		return
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]

		// Finder rule: when sorting by a time field (ModTime/CreateTime),
		// folders and files are mixed. For other fields (Name, Size, Kind),
		// folders are placed first.
		if opts.Field != SortByModTime && opts.Field != SortByCreateTime {
			if a.IsDir != b.IsDir {
				return a.IsDir // folders first
			}
		}

		var cmp int
		switch opts.Field {
		case SortByModTime:
			cmp = compareModTime(a, b)
		case SortByCreateTime:
			cmp = compareCreateTime(a, b)
		case SortBySize:
			cmp = compareSize(a, b)
		case SortByKind:
			cmp = compareKind(a, b)
		default: // SortByName
			cmp = NaturalCompare(a.Name, b.Name)
		}

		if cmp == 0 {
			cmp = NaturalCompare(a.Name, b.Name)
		}

		if opts.Direction == SortDesc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func compareModTime(a, b FileInfo) int {
	if a.ModTime.Equal(b.ModTime) {
		return 0
	}
	if a.ModTime.Before(b.ModTime) {
		return -1
	}
	return 1
}

// effectiveCreateTime returns the sortable creation time; entries without a
// birthtime (e.g. archive VFS entries) fall back to their modification time.
func effectiveCreateTime(f FileInfo) time.Time {
	if f.CreateTime.IsZero() {
		return f.ModTime
	}
	return f.CreateTime
}

func compareCreateTime(a, b FileInfo) int {
	aTime, bTime := effectiveCreateTime(a), effectiveCreateTime(b)
	if aTime.Equal(bTime) {
		return 0
	}
	if aTime.Before(bTime) {
		return -1
	}
	return 1
}

func compareSize(a, b FileInfo) int {
	if a.Size == b.Size {
		return 0
	}
	if a.Size < b.Size {
		return -1
	}
	return 1
}

func compareKind(a, b FileInfo) int {
	cmp := strings.Compare(strings.ToLower(a.Kind), strings.ToLower(b.Kind))
	if cmp != 0 {
		return cmp
	}
	return NaturalCompare(a.Name, b.Name)
}

func isDigitRune(r rune) bool {
	if r < utf8.RuneSelf {
		return r >= '0' && r <= '9'
	}
	return unicode.IsDigit(r)
}

func toLowerRune(r rune) rune {
	if r < utf8.RuneSelf {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}
	return unicode.ToLower(r)
}

// NaturalCompare compares strings naturally, treating embedded numeric sequences as numbers.
// It iterates UTF-8 runes directly with zero heap allocations.
func NaturalCompare(s1, s2 string) int {
	len1, len2 := len(s1), len(s2)
	i, j := 0, 0

	for i < len1 && j < len2 {
		var ch1, ch2 rune
		var w1, w2 int

		if b1 := s1[i]; b1 < utf8.RuneSelf {
			ch1, w1 = rune(b1), 1
		} else {
			ch1, w1 = utf8.DecodeRuneInString(s1[i:])
		}
		if b2 := s2[j]; b2 < utf8.RuneSelf {
			ch2, w2 = rune(b2), 1
		} else {
			ch2, w2 = utf8.DecodeRuneInString(s2[j:])
		}

		if isDigitRune(ch1) && isDigitRune(ch2) {
			numStart1, numStart2 := i, j
			i += w1
			for i < len1 {
				var r rune
				var w int
				if b := s1[i]; b < utf8.RuneSelf {
					r, w = rune(b), 1
				} else {
					r, w = utf8.DecodeRuneInString(s1[i:])
				}
				if !isDigitRune(r) {
					break
				}
				i += w
			}
			j += w2
			for j < len2 {
				var r rune
				var w int
				if b := s2[j]; b < utf8.RuneSelf {
					r, w = rune(b), 1
				} else {
					r, w = utf8.DecodeRuneInString(s2[j:])
				}
				if !isDigitRune(r) {
					break
				}
				j += w
			}

			n1 := numStart1
			for n1 < i && s1[n1] == '0' {
				n1++
			}
			n2 := numStart2
			for n2 < j && s2[n2] == '0' {
				n2++
			}

			n1Str := s1[n1:i]
			n2Str := s2[n2:j]

			if len(n1Str) != len(n2Str) {
				if len(n1Str) < len(n2Str) {
					return -1
				}
				return 1
			}
			if n1Str != n2Str {
				if n1Str < n2Str {
					return -1
				}
				return 1
			}
			continue
		}

		lower1 := toLowerRune(ch1)
		lower2 := toLowerRune(ch2)
		if lower1 != lower2 {
			if lower1 < lower2 {
				return -1
			}
			return 1
		}
		i += w1
		j += w2
	}

	if i < len1 {
		return 1
	}
	if j < len2 {
		return -1
	}
	return 0
}
