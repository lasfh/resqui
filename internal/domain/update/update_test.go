package update

import "testing"

func TestSettingsEnabled(t *testing.T) {
	t.Parallel()
	tr := true
	fa := false
	cases := []struct {
		name string
		s    Settings
		want bool
	}{
		{"nil usa padrão ligado", Settings{}, true},
		{"true explícito", Settings{CheckEnabled: &tr}, true},
		{"false explícito", Settings{CheckEnabled: &fa}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.s.Enabled(); got != tc.want {
				t.Errorf("Enabled() = %v, quer %v", got, tc.want)
			}
		})
	}
}

func TestNormalizeVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"v0.1.0", "0.1.0"},
		{"V1.2.3", "1.2.3"},
		{" 0.2.0 ", "0.2.0"},
		{"vv1.0.0", "v1.0.0"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeVersion(tc.in); got != tc.want {
			t.Errorf("NormalizeVersion(%q) = %q, quer %q", tc.in, got, tc.want)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b   string
		want   int
		wantOK bool
	}{
		{"1.0", "1.0.0", 0, true},
		{"1.0", "1.0.1", -1, true},
		{"v0.2.0", "0.1.0", 1, true},
		{"1.0.0-rc.1", "1.0.0", -1, true},
		{"1.0.0-alpha.2", "1.0.0-alpha.10", -1, true},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1, true},
		{"1.0.0-1", "1.0.0-alpha", -1, true},
		{"1.0.0+build.1", "1.0.0+build.2", 0, true},
		{"dev", "0.2.0", 0, false},
		{"", "0.2.0", 0, false},
		{"1.0.0-", "1.0.0", 0, false},
		{"1.2.3.4", "1.2.3", 0, false},
		{"1.-2.0", "1.2.0", 0, false},
	}
	for _, tc := range cases {
		got, ok := CompareVersions(tc.a, tc.b)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = (%d, %v), quer (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestIsNewer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"1.0", "1.0.0", false},
		{"1.0", "1.0.1", true},
		{"0.1.0", "v0.2.0", true},
		{"v0.2.0", "0.1.9", false},
		{"1.0.0-rc.1", "1.0.0", true},
		{"dev", "0.2.0", false},
		{"0.1.0", "invalid", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.current, tc.latest); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, quer %v", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestSanitizeReleaseURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"https://github.com/lasfh/resqui/releases/tag/v0.2.0", "https://github.com/lasfh/resqui/releases/tag/v0.2.0"},
		{"https://resqui.com/downloads", "https://resqui.com/downloads"},
		{"https://www.resqui.com/downloads", "https://www.resqui.com/downloads"},
		{"http://github.com/lasfh/resqui/releases/latest", ""},
		{"javascript:alert(1)", ""},
		{"https://user:pass@github.com/lasfh/resqui", ""},
		{"https://evil.example/releases/tag/v0.2.0", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := SanitizeReleaseURL(tc.in); got != tc.want {
			t.Errorf("SanitizeReleaseURL(%q) = %q, quer %q", tc.in, got, tc.want)
		}
	}
}
