package controllers

import "testing"

func TestSanitizeCustomCSS(t *testing.T) {
	if _, err := sanitizeCustomCSS(".card{color:red}"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"@import url(https://evil.example/x.css);",
		"a{background:url(https://evil.example/x.png)}",
		"a{width:expression(alert(1))}",
		"a{background:javascript:alert(1)}",
		"</style><script>alert(1)</script>",
	} {
		if _, err := sanitizeCustomCSS(bad); err == nil {
			t.Errorf("lolos: %s", bad)
		}
	}
	if _, err := sanitizeCustomCSS("a{background:url(/static/x.png)}"); err != nil {
		t.Fatal(err)
	}
}
