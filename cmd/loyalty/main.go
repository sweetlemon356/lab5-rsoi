package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	httpadapter "github.com/sweetlemon356/lab5-rsoi/internal/loyalty/adapters/http"
	"github.com/sweetlemon356/lab5-rsoi/internal/loyalty/adapters/postgres"
	"github.com/sweetlemon356/lab5-rsoi/internal/loyalty/application"
	"github.com/sweetlemon356/lab5-rsoi/internal/platform/server"
)

func main() {
	os.Exit(server.Main(":8050", []string{"loyalty", "loyalty_reservations"}, buildHandler))
}

func buildHandler(pool *pgxpool.Pool, logger *slog.Logger, cfg server.Config) http.Handler {
	repository := postgres.NewRepository(pool)
	service := application.NewService(repository)
	return httpadapter.NewHandler(service, pool.Ping, cfg.RequestTimeout, logger)
}
