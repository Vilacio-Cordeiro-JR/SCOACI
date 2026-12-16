# Como contribuir

1. Leia o [Guia de desenvolvimento](docs/DESENVOLVIMENTO.md), principalmente as regras de arquitetura (seção 4) e de
   segurança e LGPD (seção 12). Para entender um arquivo específico, use o
   [Manual do desenvolvedor](docs/manual/README.md).
2. Crie uma branch a partir de `main` (`main` é produção: cada push publica o sistema).
3. Faça a alteração com testes. Antes de enviar:

   ```bash
   gofmt -l .            # deve sair vazio
   go vet ./...
   go test -count=1 ./...  # com PostgreSQL de teste ativo (SCOACI_TEST_PG)
   ```

4. Abra um pull request explicando **o que muda para quem usa** e como foi testado.

## Checklist do pull request

- [ ] Permissões conferidas no servidor (e testadas para acesso negado).
- [ ] SQL parametrizado; textos do servidor escapados com `esc()` no front.
- [ ] Nenhum dado real (nomes, processos, telefones, IPs) nem segredo no código, testes, migrações ou capturas.
- [ ] Migração nova começa com `SET LOCAL search_path = scoaci, public;` e não altera migração já aplicada.
- [ ] Front alterado: `make web` rodado e manifesto de hashes atualizado.
- [ ] Mudou algo para o usuário: manual do usuário (`web/src/ViewManual.html`) atualizado.
- [ ] Dado pessoal novo: inventário do [SECURITY.md](SECURITY.md) atualizado.

## Problemas e sugestões

Use as issues para erros e ideias. **Falhas de segurança não vão para issue pública** — veja [SECURITY.md](SECURITY.md).
Nas issues, descreva o problema com dados fictícios: nada de nomes de servidores ou números de processos reais.
