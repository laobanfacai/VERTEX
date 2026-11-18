package agent

import "testing"

func TestParseTechComponent(t *testing.T) {
	cases := []struct {
		in, wantP, wantV string
	}{
		{"WordPress 6.4.2", "wordpress", "6.4.2"},
		{"nginx/1.18.0", "nginx", "1.18.0"},
		{"Elementor (plugin) 3.5.1", "elementor plugin", "3.5.1"},
		{"PHP", "php", ""},
		{"Apache HTTP Server 2.4.49", "apache", "2.4.49"},
		{"jQuery_3.6.0", "jquery", "3.6.0"},
		{"", "", ""},
		{"Microsoft IIS 10.0", "iis", "10.0"},
	}
	for _, c := range cases {
		p, v := parseTechComponent(c.in)
		if p != c.wantP || v != c.wantV {
			t.Errorf("parseTechComponent(%q) = (%q, %q); want (%q, %q)", c.in, p, v, c.wantP, c.wantV)
		}
	}
}
