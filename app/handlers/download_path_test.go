package handlers

import "testing"

func TestDownloadRelativePath(t *testing.T) {
	cases := map[string]string{
		"/reports/a.pdf":             "reports/a.pdf",
		"reports/a.pdf":              "reports/a.pdf",
		"/../../etc/shadow":          "etc/shadow",
		"../../liman/keys/service":   "liman/keys/service",
		"/reports/../../server/.env": "server/.env",
		"//cache//x":                 "cache/x",
		"/":                          "",
		"":                           "",
	}
	for in, want := range cases {
		if got := downloadRelativePath(in); got != want {
			t.Errorf("downloadRelativePath(%q) = %q, want %q", in, got, want)
		}
	}
}
