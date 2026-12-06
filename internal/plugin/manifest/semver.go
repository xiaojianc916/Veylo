package manifest

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a parsed major.minor.patch version.
type Version struct {
	Major, Minor, Patch int
}

// ParseVersion parses "2.0.1".
func ParseVersion(s string) (Version, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("version %q must be major.minor or major.minor.patch", s)
	}
	var v Version
	nums := []*int{&v.Major, &v.Minor, &v.Patch}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("version %q has a non-numeric part", s)
		}
		*nums[i] = n
	}
	return v, nil
}

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for _, pair := range [][2]int{{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	return 0
}

// String renders the version.
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Satisfies reports whether version meets a constraint. Constraints are comma
// separated and each is one of:
//
//	>=1.2  >1.2  <=1.2  <1.2  =1.2  1.2 (same as =)
//	^1.2  (same major, minor at least 2)  ~1.2.3 (same major.minor, patch at least 3)
func Satisfies(version, constraint string) (bool, error) {
	have, err := ParseVersion(version)
	if err != nil {
		return false, err
	}
	for _, part := range strings.Split(constraint, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		op := "="
		for _, candidate := range []string{">=", "<=", ">", "<", "=", "^", "~"} {
			if strings.HasPrefix(part, candidate) {
				op = candidate
				part = strings.TrimSpace(strings.TrimPrefix(part, candidate))
				break
			}
		}
		want, err := ParseVersion(part)
		if err != nil {
			return false, err
		}
		ok := false
		switch op {
		case ">=":
			ok = have.Compare(want) >= 0
		case ">":
			ok = have.Compare(want) > 0
		case "<=":
			ok = have.Compare(want) <= 0
		case "<":
			ok = have.Compare(want) < 0
		case "=":
			ok = have.Compare(want) == 0
		case "^":
			ok = have.Major == want.Major && have.Compare(want) >= 0
		case "~":
			ok = have.Major == want.Major && have.Minor == want.Minor && have.Patch >= want.Patch
		default:
			return false, fmt.Errorf("unknown operator %q", op)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}
