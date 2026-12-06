-- +goose Up
-- Esta migração importou, uma única vez, o histórico de auditoria da planilha antiga (sistema em Sheets).
-- O conteúdo foi retirado do repositório por conter dados pessoais (nomes de servidores) e números de processos (LGPD):
-- os registros já estão no banco de produção. Em instalações novas ela não faz nada; o número da versão é mantido
-- para não desalinhar o histórico do goose.
SELECT 1;

-- +goose Down
SELECT 1;
