package perdidos

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// Paridade: o plano gerado em Go é IDÊNTICO ao do gerarPlano_ original do Apps Script
// (fixture produzida executando o Perdidos.js em Node).
func TestPlanoIdenticoAoGAS(t *testing.T) {
	b, err := os.ReadFile("testdata/planos_gas.json")
	if err != nil {
		t.Fatal(err)
	}
	var casos []struct {
		Origem, Raio int
		Numero       string
		Plano        map[string][][]any
	}
	if err := json.Unmarshal(b, &casos); err != nil {
		t.Fatal(err)
	}
	manuais := []ItemPlano{{Caixa: 777, Motivo: "personalizada (Ana)"}, {Caixa: 1234, Motivo: "dup"}}
	for _, c := range casos {
		got := GerarPlano(c.Origem, c.Raio, c.Numero, manuais)
		for pop := 1; pop <= 4; pop++ {
			var esperado [][]any
			for _, it := range c.Plano[string(rune('0'+pop))] {
				e := []any{it[0], it[1]}
				if len(it) > 2 {
					e = append(e, it[2])
				}
				esperado = append(esperado, e)
			}
			var obtido [][]any
			for _, it := range got[pop] {
				e := []any{float64(it.Caixa), it.Motivo}
				if it.Manual {
					e = append(e, "manual")
				}
				obtido = append(obtido, e)
			}
			if !reflect.DeepEqual(esperado, obtido) {
				t.Errorf("origem=%d raio=%d nº=%s POP %d\n GAS: %v\n Go : %v", c.Origem, c.Raio, c.Numero, pop, esperado, obtido)
			}
		}
	}
}

func TestRegrasBasicas(t *testing.T) {
	if got := PermutacoesDigitos(123); !reflect.DeepEqual(got, []int{132, 213, 231, 312, 321}) {
		t.Fatalf("permutações: %v", got)
	}
	p := GerarPlano(0, 5, "4321", nil)
	if len(p[2]) != 0 || len(p[3]) != 0 || len(p[1]) != 10 {
		t.Fatalf("caixa 0: POP2/3 desligados e 2X no POP1: %v", p)
	}
	if RaioValido("0") != 5 || RaioValido("99") != 50 || RaioValido("x") != 5 || RaioValido("7") != 7 {
		t.Fatal("raio")
	}
}
