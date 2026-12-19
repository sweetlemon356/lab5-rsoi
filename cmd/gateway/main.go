package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sweetlemon356/lab5-rsoi/internal/gateway/adapters/clients"
	httpadapter "github.com/sweetlemon356/lab5-rsoi/internal/gateway/adapters/http"
	"github.com/sweetlemon356/lab5-rsoi/internal/gateway/application"
	"github.com/sweetlemon356/lab5-rsoi/internal/gateway/config"
	"github.com/sweetlemon356/lab5-rsoi/internal/platform/auth"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check the local Gateway health endpoint and exit")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err == nil {
		if *healthcheck {
			err = checkHealth(cfg.Address)
		} else {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			err = run(ctx, cfg, logger)
		}
	}
	if err != nil {
		logger.Error("gateway failed", "error", err)
		os.Exit(1)
	}
}

func buildHandler(cfg config.Config, logger *slog.Logger, httpClient *http.Client) http.Handler {
	handler, _ := buildServiceHandler(cfg, logger, httpClient, nil)
	return handler
}

func buildServiceHandler(cfg config.Config, logger *slog.Logger, httpClient *http.Client, queue *application.MemoryRetryQueue) (http.Handler, func(context.Context, application.CleanupTask) error) {
	reservation := clients.NewReservationHTTPClient(cfg.ReservationURL, httpClient)
	payment := clients.NewPaymentHTTPClient(cfg.PaymentURL, httpClient)
	loyalty := clients.NewLoyaltyHTTPClient(cfg.LoyaltyURL, httpClient)
	newID := func() (string, error) { id, err := uuid.NewRandom(); return id.String(), err }
	var options []application.Option
	if queue != nil {
		options = append(options, application.WithRetryQueue(queue))
	}
	service := application.NewService(reservation, payment, loyalty, newID, cfg.CleanupTimeout, options...)

	return httpadapter.NewHandler(service, cfg.RequestTimeout, logger), service.Cleanup
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	oidc := auth.LoadConfig()
	validator, err := auth.NewValidator(oidc)
	if err != nil {
		return err
	}
	startup, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	if err := validator.Warm(startup); err != nil {
		logger.Warn("could not preload OIDC signing keys", "error", err)
	}
	cancelStartup()
	worker, err := auth.NewWorker(oidc, os.Getenv("OIDC_WORKER_CLIENT_SECRET"))
	if err != nil {
		return err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{
		Timeout:       cfg.ClientTimeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	var queue *application.MemoryRetryQueue
	if worker != nil {
		queue = application.NewMemoryRetryQueue(10000)
	}
	handler, cleanup := buildServiceHandler(cfg, logger, client, queue)
	if worker != nil {
		stopWorker := startCleanupWorker(worker, queue, cleanup, cfg.CleanupTimeout, logger)
		defer stopWorker()
	}
	server := &http.Server{
		Addr: cfg.Address, Handler: validator.Protect(handler, false),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: cfg.RequestTimeout + cfg.CleanupTimeout + time.Second, IdleTimeout: 60 * time.Second,
	}
	finished := make(chan error, 1)
	go func() { finished <- server.ListenAndServe() }()
	logger.Info("gateway starting", "address", cfg.Address)
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		if err := <-finished; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		logger.Info("gateway stopped")
		return nil
	}
}

func startCleanupWorker(worker *auth.Worker, queue *application.MemoryRetryQueue, cleanup func(context.Context, application.CleanupTask) error, timeout time.Duration, logger *slog.Logger) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue.Run(ctx, 10*time.Second, timeout, func(ctx context.Context, task application.CleanupTask) error {
			token, err := worker.Token(ctx)
			if err != nil {
				return err
			}
			return cleanup(auth.WithBearer(ctx, token), task)
		}, logger)
	}()
	return func() {
		cancel()
		<-done
	}
}

func checkHealth(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get("http://" + net.JoinHostPort(host, port) + "/manage/health")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health status %d", response.StatusCode)
	}
	return nil
}
