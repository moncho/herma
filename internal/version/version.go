// Package version holds the version stamped into the binary at build time.
package version

import "runtime/debug"

// Version is set by the linker from the release tag (see the Makefile).
// Without that, it is the version Go records in the binary: the tag for
// go install module@vX.Y.Z, and one derived from the checkout for a plain
// go build, such as v0.5.0+dirty. A build with no such record stays dev.
var Version = "dev"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = resolve(Version, info.Main.Version)
	}
}

// resolve keeps a linker-set version and otherwise uses the recorded module
// version, leaving dev when Go recorded none, as with -buildvcs=false.
func resolve(stamped, module string) string {
	if stamped != "dev" || module == "" || module == "(devel)" {
		return stamped
	}
	return module
}
