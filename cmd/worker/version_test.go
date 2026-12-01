package main

import "testing"

func TestParseCoreVersion(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "xray full banner",
			raw:  "Xray 26.11.9 (Xray, Penetrates Everything.) 1234abcd (go1.24.0 linux/amd64)\nA unified platform for anti-censorship.",
			want: "v26.11.9",
		},
		{
			name: "sing-box version output",
			raw:  "sing-box version 1.11.4\n\nEnvironment: go1.23.4 linux/amd64",
			want: "v1.11.4",
		},
		{
			name: "prerelease version",
			raw:  "sing-box version 1.12.0-beta.1",
			want: "v1.12.0-beta.1",
		},
		{
			name: "already prefixed",
			raw:  "v25.1.30",
			want: "v25.1.30",
		},
		{
			name: "empty output",
			raw:  "  \n  ",
			want: "",
		},
		{
			name: "unmatched fallback",
			raw:  "custom-build",
			want: "custom-build",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseCoreVersion(tc.raw); got != tc.want {
				t.Fatalf("parseCoreVersion(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
