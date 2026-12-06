// Package pgmini é um driver database/sql MÍNIMO para PostgreSQL, usado SOMENTE nos testes de integração
// (em produção o driver é o pgx). Implementa o protocolo v3 estendido em formato texto, com autenticação "trust"
// por socket Unix — exatamente o cenário de um PostgreSQL local de testes.
//
// DSN: "host=/tmp port=5432 user=postgres dbname=postgres search_path=scoaci,public"
package pgmini

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

func init() { sql.Register("pgmini", Driver{}) }

type Driver struct{}

func (Driver) Open(dsn string) (driver.Conn, error) {
	p := map[string]string{"host": "/tmp", "port": "5432", "user": "postgres", "dbname": "postgres"}
	for _, kv := range strings.Fields(dsn) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			p[k] = v
		}
	}
	var nc net.Conn
	var err error
	if strings.HasPrefix(p["host"], "/") {
		nc, err = net.Dial("unix", fmt.Sprintf("%s/.s.PGSQL.%s", p["host"], p["port"]))
	} else {
		nc, err = net.Dial("tcp", p["host"]+":"+p["port"])
	}
	if err != nil {
		return nil, err
	}
	c := &conn{nc: nc, r: bufio.NewReader(nc)}
	// Startup
	var b []byte
	b = binary.BigEndian.AppendUint32(b, 196608)
	params := []string{"user", p["user"], "database", p["dbname"], "TimeZone", "UTC", "DateStyle", "ISO"}
	if sp := p["search_path"]; sp != "" {
		params = append(params, "search_path", sp)
	}
	for _, s := range params {
		b = append(append(b, s...), 0)
	}
	b = append(b, 0)
	msg := binary.BigEndian.AppendUint32(nil, uint32(len(b)+4))
	if _, err := nc.Write(append(msg, b...)); err != nil {
		return nil, err
	}
	for {
		t, corpo, err := c.ler()
		if err != nil {
			return nil, err
		}
		switch t {
		case 'R':
			if binary.BigEndian.Uint32(corpo) != 0 {
				return nil, errors.New("pgmini: apenas autenticação trust é suportada")
			}
		case 'E':
			return nil, erroPg(corpo)
		case 'Z':
			return c, nil
		}
	}
}

type conn struct {
	nc   net.Conn
	r    *bufio.Reader
	ruim bool
}

func (c *conn) ler() (byte, []byte, error) {
	var cab [5]byte
	if _, err := io.ReadFull(c.r, cab[:]); err != nil {
		c.ruim = true
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint32(cab[1:])) - 4
	corpo := make([]byte, n)
	if _, err := io.ReadFull(c.r, corpo); err != nil {
		c.ruim = true
		return 0, nil, err
	}
	return cab[0], corpo, nil
}

func mensagem(t byte, corpo []byte) []byte {
	m := []byte{t}
	m = binary.BigEndian.AppendUint32(m, uint32(len(corpo)+4))
	return append(m, corpo...)
}

// Erro do servidor com SQLSTATE (mesma interface usada pelo pgconn.PgError do pgx).
type Erro struct{ Codigo, Msg, Detalhe, Restricao string }

func (e *Erro) Error() string {
	s := "ERRO " + e.Codigo + ": " + e.Msg
	if e.Restricao != "" {
		s += " (restrição " + e.Restricao + ")"
	}
	return s
}
func (e *Erro) SQLState() string { return e.Codigo }

func erroPg(corpo []byte) error {
	e := &Erro{}
	for len(corpo) > 1 {
		campo := corpo[0]
		fim := strings.IndexByte(string(corpo[1:]), 0)
		if fim < 0 {
			break
		}
		v := string(corpo[1 : 1+fim])
		switch campo {
		case 'C':
			e.Codigo = v
		case 'M':
			e.Msg = v
		case 'D':
			e.Detalhe = v
		case 'n':
			e.Restricao = v
		}
		corpo = corpo[2+fim:]
	}
	return e
}

type resultado struct {
	colunas  []string
	tipos    []uint32
	linhas   [][]driver.Value
	afetadas int64
}

func (c *conn) executar(ctx context.Context, query string, args []driver.NamedValue) (*resultado, error) {
	if c.ruim {
		return nil, driver.ErrBadConn
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.nc.SetDeadline(dl)
		defer c.nc.SetDeadline(time.Time{})
	}
	var parse []byte
	parse = append(append(parse, 0), query...)
	parse = append(parse, 0, 0, 0)
	var bind []byte
	bind = append(bind, 0, 0) // portal, statement
	bind = append(bind, 0, 0) // formatos de parâmetro: todos texto
	bind = binary.BigEndian.AppendUint16(bind, uint16(len(args)))
	for _, a := range args {
		v, nulo := codificar(a.Value)
		if nulo {
			bind = binary.BigEndian.AppendUint32(bind, 0xFFFFFFFF)
			continue
		}
		bind = binary.BigEndian.AppendUint32(bind, uint32(len(v)))
		bind = append(bind, v...)
	}
	bind = append(bind, 0, 0) // resultados: texto
	var out []byte
	out = append(out, mensagem('P', parse)...)
	out = append(out, mensagem('B', bind)...)
	out = append(out, mensagem('D', []byte{'P', 0})...)
	out = append(out, mensagem('E', []byte{0, 0, 0, 0, 0})...)
	out = append(out, mensagem('S', nil)...)
	if _, err := c.nc.Write(out); err != nil {
		c.ruim = true
		return nil, err
	}
	res := &resultado{}
	var erroSrv error
	for {
		t, corpo, err := c.ler()
		if err != nil {
			return nil, err
		}
		switch t {
		case 'T':
			n := int(binary.BigEndian.Uint16(corpo))
			p := corpo[2:]
			for i := 0; i < n; i++ {
				z := strings.IndexByte(string(p), 0)
				res.colunas = append(res.colunas, string(p[:z]))
				p = p[z+1:]
				res.tipos = append(res.tipos, binary.BigEndian.Uint32(p[6:10]))
				p = p[18:]
			}
		case 'D':
			n := int(binary.BigEndian.Uint16(corpo))
			p := corpo[2:]
			linha := make([]driver.Value, n)
			for i := 0; i < n; i++ {
				tam := int32(binary.BigEndian.Uint32(p))
				p = p[4:]
				if tam < 0 {
					continue
				}
				linha[i], err = decodificar(res.tipos[i], string(p[:tam]))
				if err != nil {
					erroSrv = err
				}
				p = p[tam:]
			}
			res.linhas = append(res.linhas, linha)
		case 'C':
			partes := strings.Fields(strings.TrimRight(string(corpo), "\x00"))
			if len(partes) > 0 {
				res.afetadas, _ = strconv.ParseInt(partes[len(partes)-1], 10, 64)
			}
		case 'E':
			erroSrv = erroPg(corpo)
		case 'Z':
			if erroSrv != nil {
				return nil, erroSrv
			}
			return res, nil
		}
	}
}

func codificar(v any) ([]byte, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case int64:
		return []byte(strconv.FormatInt(x, 10)), false
	case float64:
		return []byte(strconv.FormatFloat(x, 'g', -1, 64)), false
	case bool:
		if x {
			return []byte("t"), false
		}
		return []byte("f"), false
	case []byte:
		return []byte(`\x` + hex.EncodeToString(x)), false
	case string:
		return []byte(x), false
	case time.Time:
		return []byte(x.UTC().Format("2006-01-02 15:04:05.999999Z07:00")), false
	}
	return []byte(fmt.Sprint(v)), false
}

func decodificar(oid uint32, s string) (driver.Value, error) {
	switch oid {
	case 16:
		return s == "t", nil
	case 20, 21, 23, 26:
		return strconv.ParseInt(s, 10, 64)
	case 700, 701:
		return strconv.ParseFloat(s, 64)
	case 17:
		return hex.DecodeString(strings.TrimPrefix(s, `\x`))
	case 1082:
		return time.Parse("2006-01-02", s)
	case 1114:
		return time.Parse("2006-01-02 15:04:05.999999", s)
	case 1184:
		for _, l := range []string{"2006-01-02 15:04:05.999999Z07", "2006-01-02 15:04:05.999999Z07:00"} {
			if t, err := time.Parse(l, s); err == nil {
				return t, nil
			}
		}
		return nil, fmt.Errorf("pgmini: timestamptz inválido %q", s)
	}
	return s, nil
}

// ---- interfaces database/sql ----

func (c *conn) Prepare(q string) (driver.Stmt, error) { return &stmt{c: c, q: q}, nil }
func (c *conn) Close() error                          { _, _ = c.nc.Write(mensagem('X', nil)); return c.nc.Close() }
func (c *conn) Begin() (driver.Tx, error)             { return c.BeginTx(context.Background(), driver.TxOptions{}) }
func (c *conn) IsValid() bool                         { return !c.ruim }

func (c *conn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	q := "BEGIN"
	if sql.IsolationLevel(o.Isolation) == sql.LevelSerializable {
		q += " ISOLATION LEVEL SERIALIZABLE"
	}
	if _, err := c.executar(ctx, q, nil); err != nil {
		return nil, err
	}
	return tx{c}, nil
}

func (c *conn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	r, err := c.executar(ctx, q, a)
	if err != nil {
		return nil, err
	}
	return driver.RowsAffected(r.afetadas), nil
}

func (c *conn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	r, err := c.executar(ctx, q, a)
	if err != nil {
		return nil, err
	}
	return &linhas{r: r}, nil
}

func (c *conn) Ping(ctx context.Context) error {
	_, err := c.executar(ctx, "SELECT 1", nil)
	return err
}

type tx struct{ c *conn }

func (t tx) Commit() error { _, err := t.c.executar(context.Background(), "COMMIT", nil); return err }
func (t tx) Rollback() error {
	_, err := t.c.executar(context.Background(), "ROLLBACK", nil)
	return err
}

type stmt struct {
	c *conn
	q string
}

func (s *stmt) Close() error  { return nil }
func (s *stmt) NumInput() int { return -1 }
func (s *stmt) Exec(a []driver.Value) (driver.Result, error) {
	return s.c.ExecContext(context.Background(), s.q, nomeados(a))
}
func (s *stmt) Query(a []driver.Value) (driver.Rows, error) {
	return s.c.QueryContext(context.Background(), s.q, nomeados(a))
}

func nomeados(a []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(a))
	for i, v := range a {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}

type linhas struct {
	r *resultado
	i int
}

func (l *linhas) Columns() []string { return l.r.colunas }
func (l *linhas) Close() error      { return nil }
func (l *linhas) Next(dest []driver.Value) error {
	if l.i >= len(l.r.linhas) {
		return io.EOF
	}
	copy(dest, l.r.linhas[l.i])
	l.i++
	return nil
}
