// Package espelho é o Model do espelho do banco no Google Sheets.
//
//	banco ──(gatilhos → espelho_fila)──► Despachar ──HTTP──► Apps Script ──► abas da planilha
//	planilha ──(onEdit)──► /interno/espelho/editar ──► AplicarEdicao/AplicarInsercao ──► banco
//
// A fila é gravada na mesma transação da alteração (nada se perde). O envio acontece quando o banco já está
// acordado (após ações no site, no cron ou a pedido da planilha): o espelho não acorda o Neon sozinho.
package espelho

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scoaci/internal/model/comum"
)

// Destinos na planilha: "auditoria" vai para a aba AUDIT (primeira aba, só inserção); o resto, uma aba por tabela.
const (
	PlanilhaEspelho   = "espelho"
	PlanilhaAuditoria = "auditoria"
)

// Tabela descreve uma aba espelhada: colunas exibidas (na ordem) e rótulos do cabeçalho.
type Tabela struct {
	Nome     string   // tabela no banco = nome da aba
	Planilha string   // espelho | auditoria
	PK       []string // colunas da chave (compostas viram "a|b")
	Colunas  []string // colunas exibidas, na ordem
	Rotulos  []string // cabeçalho exibido (mesma ordem de Colunas)
	Omitir   []string // nunca saem do banco (também omitidas pelo gatilho)
}

func t(nome string, pk []string, cols ...string) Tabela {
	return Tabela{Nome: nome, Planilha: PlanilhaEspelho, PK: pk, Colunas: cols, Rotulos: cols}
}

// Tabelas espelhadas. A mesma lista (nomes) está nos gatilhos da migração 00004.
var Tabelas = []Tabela{
	t("processos", []string{"id"}, "id", "numero", "ano", "caixa", "atualizado_em"),
	t("pendencias", []string{"id"}, "id", "tipo", "processo_id", "caixa", "status", "pedido_vezes", "registrado_por", "criado_em",
		"ultimo_pedido_por", "ultimo_pedido_em", "atendido_por", "atendido_em", "perdido_busca_id"),
	t("pendencia_pedidos", []string{"id"}, "id", "pendencia_id", "usuario", "caixa_informada", "origem", "criado_em"),
	t("caixas", []string{"numero"}, "numero", "setor_id", "assunto", "localizacao", "observacao", "perdida", "perdida_em", "perdida_por"),
	t("setores", []string{"id"}, "id", "nome", "grupo"),
	t("perdido_buscas", []string{"id"}, "id", "codigo", "processo_id", "caixa_origem", "raio", "status", "plano_versao", "requisitado_vezes",
		"busca_anterior_id", "pendencia_id", "registrado_por", "ultima_requisicao_por", "ultima_requisicao_em", "editado_por",
		"caixa_encontrada", "criado_em", "atualizado_em", "encerrado_em"),
	t("perdido_plano_caixas", []string{"busca_id", "caixa"}, "busca_id", "caixa"),
	t("perdido_plano_itens", []string{"busca_id", "pop", "caixa"}, "busca_id", "caixa", "pop", "ordem", "motivo", "manual"),
	t("perdido_verificacoes", []string{"busca_id", "caixa"}, "busca_id", "caixa", "encontrado", "etapa", "operador", "verificado_em"),
	t("ordens_servico", []string{"id"}, "id", "codigo", "sequencial", "classe_servico", "descricao", "prioridade", "status",
		"solicitante_nome", "solicitante_cargo", "destinos", "atendido_por", "atendido_em", "agendado_para", "agendado_por", "agendado_obs",
		"recusado_por", "recusado_em", "justificativa_recusa", "concluido_por", "concluido_em", "recorrente_id", "recorrente_nome", "ocorrencia"),
	t("os_eventos", []string{"id"}, "id", "os_id", "acao", "status_de", "status_para", "usuario", "observacao", "criado_em"),
	t("os_comentarios", []string{"id"}, "id", "os_id", "usuario", "texto", "criado_em"),
	t("os_recorrentes", []string{"id"}, "id", "nome", "classe_servico", "descricao", "prioridade", "dias_semana", "horarios", "destinos",
		"ativo", "ativo_desde", "criado_por", "criado_cargo", "ultima_ocorrencia", "ultima_geracao_em", "criado_em", "atualizado_em"),
	{Nome: "usuarios", Planilha: PlanilhaEspelho, PK: []string{"id"},
		Colunas: []string{"id", "nome", "cargo_id", "ativo", "criado_em", "atualizado_em"},
		Omitir: []string{"senha_hash", "senha_algoritmo", "senha_salt_legado", "sessao_versao", "notif_lido_ate",
			"presenca_status", "ultimo_ativo_em", "trocar_senha"}},
	t("cargos", []string{"id"}, "id", "nome", "peso", "sistema", "administrativo", "codigo_os", "criado_por", "criado_em", "atualizado_em"),
	t("notificacoes", []string{"id"}, "id", "tipo", "titulo", "corpo", "autor", "destinos", "criado_em"),
	{Nome: "auditoria", Planilha: PlanilhaAuditoria, PK: []string{"id"},
		Colunas: []string{"id", "criado_em", "usuario", "acao", "detalhes", "processos", "ip"},
		Rotulos: []string{"ID", "Data/Hora", "Usuário", "Ação", "Detalhes", "Processos", "IP"}},
}

func init() {
	for i := range Tabelas {
		if Tabelas[i].Rotulos == nil {
			Tabelas[i].Rotulos = Tabelas[i].Colunas
		}
	}
}

// Buscar devolve a definição da aba (nil se não for espelhada).
func Buscar(nome string) *Tabela {
	for i := range Tabelas {
		if Tabelas[i].Nome == nome {
			return &Tabelas[i]
		}
	}
	return nil
}

// Projetar converte a linha (jsonb do banco) nos valores exibidos, na ordem das colunas.
// Datas viram "dd/mm/aaaa hh:mm:ss" (Brasília); listas viram "a, b"; nulos viram "".
func (tb *Tabela) Projetar(dados json.RawMessage) ([]any, error) {
	var linha map[string]any
	if err := json.Unmarshal(dados, &linha); err != nil {
		return nil, err
	}
	out := make([]any, len(tb.Colunas))
	for i, c := range tb.Colunas {
		out[i] = valorExibido(linha[c])
	}
	return out, nil
}

func valorExibido(v any) any {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if len(x) >= 20 && x[4] == '-' && x[10] == 'T' {
			if tm, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return tm.In(comum.Fuso).Format("02/01/2006 15:04:05")
			}
		}
		return x
	case []any:
		partes := make([]string, len(x))
		for i, e := range x {
			partes[i] = fmt.Sprint(valorExibido(e))
		}
		return strings.Join(partes, ", ")
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
		return x
	default:
		return x
	}
}

// Item é uma linha da fila, já projetada para a planilha.
type Item struct {
	Aba     string `json:"aba"`
	Op      string `json:"op"` // I, U, D, T
	PK      string `json:"pk,omitempty"`
	Valores []any  `json:"valores,omitempty"`
}

// Aba é o cabeçalho enviado junto com os itens (o Apps Script cria/ajusta as abas sozinho).
type Aba struct {
	Planilha string   `json:"planilha"`
	Colunas  []string `json:"colunas"`
	Rotulos  []string `json:"rotulos"`
}

// Lote é o corpo enviado ao Apps Script.
type Lote struct {
	Segredo string         `json:"segredo"`
	Abas    map[string]Aba `json:"abas"`
	Itens   []Item         `json:"itens"`
}

type registroFila struct {
	ID     int64
	Tabela string
	PK     string
	Op     string
	Dados  []byte
}

// montarLote compacta a fila: por aba, só a última operação de cada chave; um "T" (tabela esvaziada)
// descarta o que veio antes dele. A auditoria é só inserção e mantém a ordem.
func montarLote(regs []registroFila) (Lote, error) {
	l := Lote{Abas: map[string]Aba{}}
	type estado struct {
		truncou bool
		ordem   []string
		ultimo  map[string]Item
	}
	porAba := map[string]*estado{}
	var abas []string
	for _, r := range regs {
		tb := Buscar(r.Tabela)
		if tb == nil {
			continue
		}
		e := porAba[r.Tabela]
		if e == nil {
			e = &estado{ultimo: map[string]Item{}}
			porAba[r.Tabela] = e
			abas = append(abas, r.Tabela)
			l.Abas[r.Tabela] = Aba{Planilha: tb.Planilha, Colunas: append([]string{"pk"}, tb.Colunas...), Rotulos: append([]string{"pk"}, tb.Rotulos...)}
		}
		if r.Op == "T" {
			e.truncou, e.ordem, e.ultimo = true, nil, map[string]Item{}
			continue
		}
		it := Item{Aba: r.Tabela, Op: r.Op, PK: r.PK}
		if r.Op != "D" {
			vals, err := tb.Projetar(r.Dados)
			if err != nil {
				return l, fmt.Errorf("fila %d: %w", r.ID, err)
			}
			it.Valores = vals
		}
		if _, ja := e.ultimo[r.PK]; !ja {
			e.ordem = append(e.ordem, r.PK)
		}
		if ant, ja := e.ultimo[r.PK]; ja && ant.Op == "I" && it.Op == "U" {
			it.Op = "I" // inserido e alterado no mesmo lote: continua sendo uma inserção
		}
		e.ultimo[r.PK] = it
	}
	for _, aba := range abas {
		e := porAba[aba]
		if e.truncou {
			l.Itens = append(l.Itens, Item{Aba: aba, Op: "T"})
		}
		for _, pk := range e.ordem {
			l.Itens = append(l.Itens, e.ultimo[pk])
		}
	}
	return l, nil
}

// expressaoPK monta a chave textual igual à do gatilho (colunas unidas por "|").
func (tb *Tabela) expressaoPK(alias string) string {
	partes := make([]string, len(tb.PK))
	for i, c := range tb.PK {
		partes[i] = alias + "." + strconv.Quote(c) + "::text"
	}
	if len(partes) == 1 {
		return partes[0]
	}
	return "concat_ws('|', " + strings.Join(partes, ", ") + ")"
}
