package winps

import "testing"

func TestQuote(t *testing.T) {
	if got := Quote("it's"); got != "'it''s'" {
		t.Errorf("%q", got)
	}
}
