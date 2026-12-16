package comum_test

import (
	"testing"

	"scoaci/internal/model/comum"
)

// Auditoria S6: número quebrado não vira caixa truncada em silêncio.
func TestCaixa(t *testing.T) {
	for _, c := range []struct {
		v  any
		n  int
		ok bool
	}{
		{"12", 12, true}, {12.0, 12, true}, {" 0 ", 0, true}, {comum.MaxCaixa, comum.MaxCaixa, true},
		{"12.7", 0, false}, {12.5, 0, false}, {"-1", 0, false}, {comum.MaxCaixa + 1, 0, false}, {"abc", 0, false}, {"1e30", 0, false},
	} {
		n, err := comum.Caixa(c.v)
		if (err == nil) != c.ok || (c.ok && n != c.n) {
			t.Errorf("Caixa(%v) = %d, %v", c.v, n, err)
		}
	}
}
