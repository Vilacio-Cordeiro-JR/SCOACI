// Comando scoaci: servidor HTTP do SCOACI (Cloud Run) e utilitários de operação.
//
//	scoaci                 inicia o servidor (padrão)
//	scoaci migrar up       aplica as migrações do banco (Cloud Run Job no deploy)
//	scoaci versao          imprime a versão do build
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // fuso America/Sao_Paulo embutido (imagem distroless)

	"scoaci/internal/aplicacao"
	"scoaci/internal/config"
	"scoaci/internal/model/acesso"
	"scoaci/internal/model/espelho"
	"scoaci/internal/model/seguranca"
	"scoaci/internal/platform/database"
	"scoaci/internal/platform/logging"
)

func main() {
	if err := executar(os.Args[1:]); err != nil {
		slog.Error("encerrado com erro", "erro", err.Error())
		os.Exit(1)
	}
}

func executar(args []string) error {
	cfg, err := config.Carregar()
	if err != nil {
		return fmt.Errorf("configuração: %w", err)
	}
	slog.SetDefault(logging.Novo(os.Stdout, cfg.NivelLog).With("servico", "scoaci", "versao", cfg.VersaoBuild))

	cmd := "servir"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "servir", "serve":
		return servir(cfg)
	case "migrar":
		sub := "up"
		if len(args) > 1 {
			sub = args[1]
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		db, err := database.Abrir(ctx, database.DriverPadrao, cfg.BancoURL, 2)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := database.Migrar(ctx, db, sub); err != nil {
			return err
		}
		// Reabre: a migração 00002 fixa o search_path no banco, e isso só vale para conexões novas.
		db.Close()
		if db, err = database.Abrir(ctx, database.DriverPadrao, cfg.BancoURL, 2); err != nil {
			return err
		}
		return acesso.GarantirAdminPadrao(ctx, db)
	case "versao":
		fmt.Println(cfg.VersaoBuild)
		return nil
	default:
		return fmt.Errorf("comando desconhecido: %q (use: servir | migrar [up|status|down] | versao)", cmd)
	}
}

func servir(cfg config.Config) error {
	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer parar()

	db, err := database.Abrir(ctx, database.DriverPadrao, cfg.BancoURL, int(cfg.BancoMaxConexoes))
	if err != nil {
		return err
	}
	defer db.Close()

	if cfg.SegredoDoBanco {
		if cfg.SegredoApp, err = seguranca.SegredoPersistente(ctx, db, "segredo_app"); err != nil {
			return err
		}
	}
	if err := espelho.Ativar(ctx, db, cfg.EspelhoURL != "" && cfg.EspelhoSegredo != ""); err != nil {
		slog.Warn("espelho: não foi possível atualizar o estado", "erro", err.Error())
	}
	if cfg.CronSegredo == "" {
		slog.Warn("CRON_SECRET ausente: endpoints de cron desligados (recorrentes seguem sendo geradas durante o uso)")
	}

	app, err := aplicacao.Construir(cfg, db)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Porta,
		Handler:           aplicacao.Handler(cfg, app),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.TimeoutRequisicao,
		WriteTimeout:      cfg.TimeoutRequisicao + 30*time.Second,
		IdleTimeout:       90 * time.Second,
	}

	erroSrv := make(chan error, 1)
	go func() {
		slog.Info("servidor no ar", "porta", cfg.Porta, "ambiente", cfg.Ambiente, "captcha", app.Captcha.Provedor())
		erroSrv <- srv.ListenAndServe()
	}()
	select {
	case err := <-erroSrv:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		slog.Info("desligando") // Cloud Run dá ~10 s após o SIGTERM
		desligar, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := srv.Shutdown(desligar); err != nil {
			return fmt.Errorf("desligamento: %w", err)
		}
	}
	return nil
}
