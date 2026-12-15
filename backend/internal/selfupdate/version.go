// Package selfupdate updates JellyIDE itself from the admin panel.
//
// Every tagged release publishes one tarball per architecture
// (jellyide_<tag>_linux_<arch>.tar.gz: the server binary, the frontend
// build and the tag helper) and a checksums.txt. The Manager checks the
// latest GitHub release, downloads and verifies the tarball, unpacks it
// under <DATA_DIR>/app/<tag>, points <DATA_DIR>/app/current at it and
// asks the process to restart. The Launcher, run first thing at startup,
// then replaces the image's own binary with the installed one when the
// installed version is newer than the image. Pulling a newer image wins
// over an older installed update, which is then cleaned up.
package selfupdate

import (
	"strconv"
	"strings"
)

// DevVersion is the version of a binary built without -ldflags; such a
// build never updates itself.
const DevVersion = "dev"

// parsed is a release version: numeric core plus an optional pre-release
// suffix ("v1.4.0-rc.1" -> [1 4 0], "rc.1").
type parsed struct {
	core []int
	pre  string
}

// parse reads "v1.2.3", "1.2", "v2.0.0-rc.1". It reports false for
// anything else ("dev", empty, garbage).
func parse(v string) (parsed, bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i] // build metadata never orders
	}
	var p parsed
	if i := strings.IndexByte(v, '-'); i >= 0 {
		p.pre = v[i+1:]
		v = v[:i]
	}
	if v == "" {
		return parsed{}, false
	}
	for _, f := range strings.Split(v, ".") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return parsed{}, false
		}
		p.core = append(p.core, n)
	}
	return p, true
}

// Compare orders two release versions: -1 when a < b, 0 when equal, 1
// when a > b. A pre-release sorts before its release. Unparseable
// versions sort before every valid one.
func Compare(a, b string) int {
	pa, oka := parse(a)
	pb, okb := parse(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	n := len(pa.core)
	if len(pb.core) > n {
		n = len(pb.core)
	}
	for i := 0; i < n; i++ {
		x, y := 0, 0
		if i < len(pa.core) {
			x = pa.core[i]
		}
		if i < len(pb.core) {
			y = pb.core[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case pa.pre == pb.pre:
		return 0
	case pa.pre == "":
		return 1
	case pb.pre == "":
		return -1
	case pa.pre < pb.pre:
		return -1
	default:
		return 1
	}
}

// IsNewer reports whether latest is strictly newer than current. An
// unparseable latest is never newer.
func IsNewer(current, latest string) bool {
	if _, ok := parse(latest); !ok {
		return false
	}
	return Compare(latest, current) > 0
}

// IsRelease reports whether v is a parseable release version (not "dev").
func IsRelease(v string) bool {
	_, ok := parse(v)
	return ok
}
