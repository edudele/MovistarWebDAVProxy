package sapi

import (
	"net/http"
	"testing"
)

func TestParseContentRange(t *testing.T) {
	cases := []struct {
		in                string
		start, end, total int64
		ok                bool
	}{
		{"bytes 2186916624-2186916625/2186962124", 2186916624, 2186916625, 2186962124, true},
		{"bytes 0-9/*", 0, 9, -1, true},
		{"bytes 10-5/100", 0, 0, 0, false},
		{"items 0-9/10", 0, 0, 0, false},
		{"", 0, 0, 0, false},
	}
	for _, c := range cases {
		s, e, tot, ok := parseContentRange(c.in)
		if ok != c.ok || (ok && (s != c.start || e != c.end || tot != c.total)) {
			t.Errorf("parseContentRange(%q) = %d,%d,%d,%v", c.in, s, e, tot, ok)
		}
	}
}

// Un 206 que empieza en otro byte distinto del pedido es un error; uno que empieza
// bien pero trae menos de lo pedido se acepta (quien lee lo retoma).
func TestCheckPartialContent(t *testing.T) {
	item := MediaItem{Name: "a.mkv", Size: 3000000000}
	mk := func(cr string, cl int64) *http.Response {
		h := http.Header{}
		h.Set("Content-Range", cr)
		return &http.Response{StatusCode: http.StatusPartialContent, Header: h, ContentLength: cl}
	}
	if err := checkPartialContent(mk("bytes 2186916624-2186916625/3000000000", 2), item, 2186916624); err != nil {
		t.Errorf("rango corto: err = %v, quiero nil", err)
	}
	if err := checkPartialContent(mk("bytes 0-2999999999/3000000000", 3000000000), item, 2186916624); err == nil {
		t.Error("inicio distinto: quiero error")
	}
}
