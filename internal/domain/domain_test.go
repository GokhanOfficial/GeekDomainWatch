package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestInputs(t *testing.T) {
	for in, want := range map[string]string{"https://user@Sub.Example.COM.:444/a?b#c": "sub.example.com", "bücher.example.com": "xn--bcher-kva.example.com", "example.com:443": "example.com"} {
		d, h, e := ParseInput(in)
		if d != "example.com" || h != want || e != nil {
			t.Fatal(in, d, h, e)
		}
	}
	for _, s := range []string{"127.0.0.1", "[::1]", "com", "example.invalid", "example..com", "-bad.example.com", "example.com:99999", strings.Repeat("a", 64) + ".example.com", "foo_bar.example.com", "x.blogspot.com"} {
		if _, _, e := ParseInput(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"badexample.com", "api.example.com:80", "https://api.example.com", "example.com/path"} {
		if _, e := Target(s, "example.com"); e == nil {
			t.Fatal(s)
		}
	}
	if v, e := Target("WWW.example.com.", "example.com"); e != nil || v != "www.example.com" {
		t.Fatal(v, e)
	}
	if days, e := Days([]int{1, 365, 7}); e != nil || !slices.Equal(days, []int{365, 7, 1}) {
		t.Fatal(days, e)
	}
	for _, d := range [][]int{nil, {1, 1}, {0}, {366}, make([]int, 13)} {
		if _, e := Days(d); e == nil {
			t.Fatal(d)
		}
	}
}
