package grpc

import "testing"

func TestIsGRPCURL(t *testing.T) {
	t.Parallel()

	cases := []struct {
		url  string
		want bool
	}{
		{"grpc://localhost:50051", true},
		{"  GRPCS://api.exemplo.com:443  ", true},
		{"http://localhost:50051", false},
		{"wss://localhost:50051", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsGRPCURL(tc.url); got != tc.want {
			t.Errorf("IsGRPCURL(%q) = %v, queria %v", tc.url, got, tc.want)
		}
	}
}

func TestStreamTypeFor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		client, server bool
		want           string
	}{
		{false, false, StreamUnary},
		{false, true, StreamServer},
		{true, false, StreamClient},
		{true, true, StreamBidi},
	}
	for _, tc := range cases {
		if got := StreamTypeFor(tc.client, tc.server); got != tc.want {
			t.Errorf("StreamTypeFor(%v, %v) = %q, queria %q", tc.client, tc.server, got, tc.want)
		}
	}
}

func TestHTTPStatusForCode(t *testing.T) {
	t.Parallel()

	cases := map[int]int{
		0: 200, 1: 499, 2: 500, 3: 400, 4: 504, 5: 404, 6: 409, 7: 403,
		8: 429, 9: 412, 10: 409, 11: 400, 12: 501, 13: 500, 14: 503, 15: 500, 16: 401, 99: 500,
	}
	for code, want := range cases {
		if got := HTTPStatusForCode(code); got != want {
			t.Errorf("HTTPStatusForCode(%d) = %d, queria %d", code, got, want)
		}
	}
}
