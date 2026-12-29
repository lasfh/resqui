package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFriendlyAddr(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty host", in: ":7378", want: "localhost:7378"},
		{name: "ipv4 wildcard", in: "0.0.0.0:7378", want: "localhost:7378"},
		{name: "ipv6 wildcard", in: "[::]:7378", want: "localhost:7378"},
		{name: "explicit loopback", in: "127.0.0.1:8080", want: "127.0.0.1:8080"},
		{name: "invalid host port passthrough", in: "not-an-addr", want: "not-an-addr"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := FriendlyAddr(tc.in); got != tc.want {
				t.Errorf("FriendlyAddr(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestBrowserAddr(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty host", in: ":7378", want: "localhost:7378"},
		{name: "ipv4 wildcard", in: "0.0.0.0:7378", want: "localhost:7378"},
		{name: "ipv6 wildcard", in: "[::]:7378", want: "localhost:7378"},
		{name: "ipv4 loopback", in: "127.0.0.1:7378", want: "localhost:7378"},
		{name: "ipv6 loopback", in: "[::1]:7378", want: "localhost:7378"},
		{name: "explicit lan ip", in: "192.168.0.5:8080", want: "192.168.0.5:8080"},
		{name: "invalid host port passthrough", in: "not-an-addr", want: "not-an-addr"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := BrowserAddr(tc.in); got != tc.want {
				t.Errorf("BrowserAddr(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestInterfaceURL(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		addr string
		want string
	}{
		{name: "ipv4 loopback", addr: "127.0.0.1:7378", want: "http://localhost:7378"},
		{name: "ipv6 loopback", addr: "[::1]:7378", want: "http://localhost:7378"},
		{name: "non-loopback wildcard", addr: "0.0.0.0:7378", want: "http://localhost:7378"},
		{name: "explicit lan ip", addr: "192.168.0.5:8080", want: "http://192.168.0.5:8080"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := InterfaceURL(tc.addr); got != tc.want {
				t.Errorf("InterfaceURL(%q) = %q, want %q", tc.addr, got, tc.want)
			}
		})
	}
}

func TestLoginURL(t *testing.T) {
	t.Parallel()

	if got := LoginURL("127.0.0.1:7378", "abc+1"); got != "http://localhost:7378/auth/callback?code=abc%2B1" {
		t.Errorf("LoginURL com código = %q", got)
	}
	if got := LoginURL("[::1]:7378", ""); got != "http://localhost:7378" {
		t.Errorf("LoginURL sem código = %q", got)
	}
}

func TestResolveToken(t *testing.T) {
	t.Parallel()

	t.Run("disabled returns empty", func(t *testing.T) {
		t.Parallel()
		db := filepath.Join(t.TempDir(), "resqui.db")
		tok, err := ResolveToken("flag", "env", true, db, func() string { return "gen" })
		if err != nil || tok != "" {
			t.Fatalf("got (%q, %v), want (\"\", nil)", tok, err)
		}
	})

	t.Run("flag wins over env", func(t *testing.T) {
		t.Parallel()
		db := filepath.Join(t.TempDir(), "resqui.db")
		tok, err := ResolveToken("from-flag", "from-env", false, db, func() string { return "gen" })
		if err != nil || tok != "from-flag" {
			t.Fatalf("got (%q, %v), want (from-flag, nil)", tok, err)
		}
	})

	t.Run("env wins over file and does not write file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		db := filepath.Join(dir, "resqui.db")
		tok, err := ResolveToken("", "from-env", false, db, func() string { return "gen" })
		if err != nil || tok != "from-env" {
			t.Fatalf("got (%q, %v), want (from-env, nil)", tok, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "token")); !os.IsNotExist(err) {
			t.Errorf("expected no token file written when env var is set")
		}
	})

	t.Run("generates and reuses persisted file with 0600", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		db := filepath.Join(dir, "resqui.db")
		tok1, err := ResolveToken("", "", false, db, func() string { return "generated-1" })
		if err != nil || tok1 != "generated-1" {
			t.Fatalf("first call: got (%q, %v)", tok1, err)
		}
		info, err := os.Stat(filepath.Join(dir, "token"))
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("token file mode = %o, want 0600", perm)
		}
		tok2, err := ResolveToken("", "", false, db, func() string { return "generated-2" })
		if err != nil || tok2 != "generated-1" {
			t.Fatalf("second call: got (%q, %v), want generated-1", tok2, err)
		}
	})
}

func TestTokenSource(t *testing.T) {
	t.Parallel()

	db := "/tmp/resqui/resqui.db"
	if got := TokenSource("f", "e", db); got != "flag -token" {
		t.Errorf("flag source = %q", got)
	}
	if got := TokenSource("", "e", db); got != "variável RESQUI_TOKEN" {
		t.Errorf("env source = %q", got)
	}
	if got := TokenSource("", "", db); got != "/tmp/resqui/token" {
		t.Errorf("file source = %q", got)
	}
}

func TestPrepareDataDir(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "resqui")
	db := filepath.Join(dir, "resqui.db")
	if err := PrepareDataDir(db, dir); err != nil {
		t.Fatalf("PrepareDataDir: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("dir perm = %o, want 0700", perm)
	}
}
