package webpush

import (
	"context"
	"time"
)

// EnviarSemValidar: só nos testes (servidor httptest não é um serviço de push conhecido).
func EnviarSemValidar(r *Remetente, ctx context.Context, ins Inscricao, m []byte, ttl time.Duration, urg bool) Resultado {
	return r.enviar(ctx, ins, m, ttl, urg)
}
