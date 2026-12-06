// Comando etl-firestore: migra os dados do SCOACI do Firestore para o PostgreSQL (F7).
//
//	# direto da API (token do gcloud; leia logo após o reset da cota, às 04:00/05:00):
//	FIRESTORE_TOKEN=$(gcloud auth print-access-token) DATABASE_URL=... go run ./cmd/etl-firestore -projeto ID -substituir
//	# ou de uma pasta com <coleção>.json (lista de documentos já decodificados ou no formato REST):
//	DATABASE_URL=... go run ./cmd/etl-firestore -pasta ./export -substituir
//
// Imprime o relatório origem x destino. Tudo roda em uma transação: falhou, nada é gravado.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scoaci/internal/etl"
	"scoaci/internal/platform/database"
)

var colecoes = []string{"usuarios", "cargos", "processos", "pendencias", "perdidos", "logs", "ordens_servico", "os_recorrentes"}

func main() {
	projeto := flag.String("projeto", "", "ID do projeto do Firestore")
	banco := flag.String("database", "(default)", "banco do Firestore")
	pasta := flag.String("pasta", "", "pasta com <coleção>.json (alternativa à API)")
	substituir := flag.Bool("substituir", false, "apaga os dados atuais do PostgreSQL antes (ensaio repetível)")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	fonte := etl.Fonte{}
	for _, c := range colecoes {
		var docs []etl.Doc
		var err error
		if *pasta != "" {
			docs, err = lerArquivo(filepath.Join(*pasta, c+".json"))
		} else {
			docs, err = lerAPI(ctx, *projeto, *banco, c, os.Getenv("FIRESTORE_TOKEN"))
		}
		if err != nil {
			log.Fatalf("%s: %v", c, err)
		}
		fonte[c] = docs
		fmt.Printf("lido %-16s %6d documento(s)\n", c, len(docs))
	}
	urlBanco := os.Getenv("DATABASE_URL_UNPOOLED")
	if urlBanco == "" {
		urlBanco = os.Getenv("DATABASE_URL")
	}
	// Protocolo simples: 1 ida e volta por comando (o Cloud Shell fica longe do banco; o padrão faz 2).
	if !strings.Contains(urlBanco, "default_query_exec_mode") {
		sep := "?"
		if strings.Contains(urlBanco, "?") {
			sep = "&"
		}
		urlBanco += sep + "default_query_exec_mode=simple_protocol"
	}
	etl.Andamento = func(m string) { fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), m) }
	fmt.Println("\nGravando no banco novo (pode levar alguns minutos; não interrompa — se falhar, nada é gravado).")
	db, err := database.Abrir(ctx, database.DriverPadrao, urlBanco, 2)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	rel, err := etl.Carregar(ctx, db, fonte, *substituir)
	if err != nil {
		log.Fatalf("CARGA DESFEITA: %v", err)
	}
	fmt.Println("\nOrigem (Firestore) x Destino (PostgreSQL):")
	for k, v := range rel.Origem {
		fmt.Printf("  %-16s %6d\n", k, v)
	}
	for k, v := range rel.Destino {
		fmt.Printf("  -> %-13s %6d\n", k, v)
	}
	for _, a := range rel.Avisos {
		fmt.Println("  aviso:", a)
	}
}

func lerArquivo(p string) ([]etl.Doc, error) {
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var brutos []map[string]any
	if err := json.Unmarshal(b, &brutos); err != nil {
		return nil, err
	}
	out := make([]etl.Doc, 0, len(brutos))
	for _, d := range brutos {
		if f, ok := d["fields"].(map[string]any); ok { // formato REST
			doc := etl.Decodificar(f)
			doc["_id"] = ultimo(fmt.Sprint(d["name"]))
			out = append(out, doc)
			continue
		}
		out = append(out, etl.Doc(d))
	}
	return out, nil
}

func lerAPI(ctx context.Context, projeto, banco, colecao, token string) ([]etl.Doc, error) {
	if projeto == "" || token == "" {
		return nil, fmt.Errorf("informe -projeto e FIRESTORE_TOKEN (gcloud auth print-access-token), ou use -pasta")
	}
	var out []etl.Doc
	pagina := ""
	for {
		u := fmt.Sprintf("https://firestore.googleapis.com/v1/projects/%s/databases/%s/documents/%s?pageSize=300&pageToken=%s",
			projeto, url.PathEscape(banco), colecao, url.QueryEscape(pagina))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Goog-User-Project", projeto) // credencial de usuário (gcloud) exige projeto de cota
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			corpo, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %d (cota esgotada? tente após o reset das 05:00): %s", resp.StatusCode, strings.TrimSpace(string(corpo)))
		}
		var r struct {
			Documents []struct {
				Name   string         `json:"name"`
				Fields map[string]any `json:"fields"`
			} `json:"documents"`
			NextPageToken string `json:"nextPageToken"`
		}
		err = json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("resposta inválida do Firestore: %w", err)
		}
		for _, d := range r.Documents {
			doc := etl.Decodificar(d.Fields)
			doc["_id"] = ultimo(d.Name)
			out = append(out, doc)
		}
		if r.NextPageToken == "" {
			return out, nil
		}
		pagina = r.NextPageToken
	}
}

func ultimo(nome string) string { return nome[strings.LastIndex(nome, "/")+1:] }
