package packages

import "testing"

func TestFormatPhoneForBlock(t *testing.T) {
	cases := []struct{ in, format, want string }{
		{"082 111 2222", "international", "+27 82 111 2222"},
		{"+27821112222", "international", "+27 82 111 2222"},
		{"+27 82 111 2222", "local", "082 111 2222"},
		{"0821112222", "local", "082 111 2222"},
		{"+44 20 7946 0958", "local", "+442079460958"},
		{"082 111 2222", "", "082 111 2222"},
	}
	for _, c := range cases {
		if got := FormatPhoneForBlock(c.in, c.format); got != c.want {
			t.Errorf("FormatPhoneForBlock(%q, %q) = %q, want %q", c.in, c.format, got, c.want)
		}
	}
}
