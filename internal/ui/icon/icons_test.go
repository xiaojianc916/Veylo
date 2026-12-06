package icon

import "testing"

// TestIconsParse guards the vendored set: every name resolves to a file, the
// file parses to a 24 DIP document, and MyGo draws all of it.
func TestIconsParse(t *testing.T) {
	if len(order) != len(assets) {
		t.Fatalf("order has %d names, assets has %d", len(order), len(assets))
	}
	for _, n := range order {
		s := SVG(n)
		if s == nil {
			t.Fatalf("%s: no icon", n)
		}
		if missing := s.Unsupported(); len(missing) > 0 {
			t.Errorf("%s: MyGo does not draw %v", n, missing)
		}
		if w, h := s.Size(); w != 24 || h != 24 {
			t.Errorf("%s: size %g×%g, want 24×24", n, w, h)
		}
	}
}

// TestUnknownNameFallsBack keeps lookup total, as plugin slots may name an
// icon the set does not carry.
func TestUnknownNameFallsBack(t *testing.T) {
	if got, want := SVG("no-such-icon"), SVG(Sparkles); got != want {
		t.Fatal("an unknown name must draw the sparkles fallback")
	}
}
