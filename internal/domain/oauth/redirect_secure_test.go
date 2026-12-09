package oauth

import (
	"context"
	"net/url"
	"testing"
)

func TestAllowPrivateHTTPRedirects(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://id.example.com/cb", true},
		{"http://localhost:4002/auth/mgl/callback", true},
		{"http://127.0.0.1:4002/auth/mgl/callback", true},
		{"http://100.64.0.8:4002/auth/mgl/callback", true},
		{"http://192.168.1.10:4002/auth/mgl/callback", true},
		{"http://10.0.0.5:4002/cb", true},
		{"http://evil.example.com/cb", false},
		{"http://8.8.8.8/cb", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.raw, err)
		}
		got := allowPrivateHTTPRedirects(context.Background(), u)
		if got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.raw, got, tc.want)
		}
	}
}
