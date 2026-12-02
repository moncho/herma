package version

import "testing"

func TestResolvePrefersTheStampThenTheModuleVersion(t *testing.T) {
	for _, c := range []struct{ stamped, module, want string }{
		{"v0.5.0", "v0.4.0", "v0.5.0"}, // make release stamps the tag
		{"dev", "v0.5.1", "v0.5.1"},    // go install module@v0.5.1
		{"dev", "(devel)", "dev"},      // go build -buildvcs=false
		{"dev", "", "dev"},             // no build info
	} {
		if got := resolve(c.stamped, c.module); got != c.want {
			t.Errorf("resolve(%q, %q) = %q, want %q", c.stamped, c.module, got, c.want)
		}
	}
}
