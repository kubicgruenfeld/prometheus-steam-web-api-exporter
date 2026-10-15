// Command prometheus-steam-web-api-exporter exports Steam player data and
// store prices as Prometheus metrics.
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

	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/promslog"
	promslogflag "github.com/prometheus/common/promslog/flag"
	"github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/web"
	"github.com/prometheus/exporter-toolkit/web/kingpinflag"

	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/collector"
	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/config"
	"github.com/kubicgruenfeld/prometheus-steam-web-api-exporter/internal/steam"
)

const name = "prometheus-steam-web-api-exporter"

func main() {
	app := kingpin.New(name, "Prometheus exporter for the Steam Web API.")
	steamFlags := config.AddFlags(app)
	metricsPath := app.Flag("web.telemetry-path", "Path under which to expose metrics.").Default("/metrics").String()
	webFlags := kingpinflag.AddFlags(app, ":6630")
	logConfig := &promslog.Config{}
	promslogflag.AddFlags(app, logConfig)
	app.Version(version.Print(name))
	app.HelpFlag.Short('h')
	kingpin.MustParse(app.Parse(os.Args[1:]))

	logger := promslog.New(logConfig)
	cfg, err := steamFlags.Load()
	if err != nil {
		logger.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	if err := run(cfg, *metricsPath, webFlags, logger); err != nil {
		logger.Error("exporter failed", "err", err)
		os.Exit(1)
	}
}

func run(cfg config.Config, metricsPath string, webFlags *web.FlagConfig, logger *slog.Logger) error {
	logger.Info("starting "+name, "version", version.Info(), "build_context", version.BuildContext())

	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewGoCollector(),
		versioncollector.NewCollector("steam_exporter"),
	)

	client := steam.NewClient(steam.Options{
		APIKey:     cfg.APIKey,
		APIURL:     cfg.APIURL,
		StoreURL:   cfg.StoreURL,
		HTTPClient: &http.Client{Timeout: cfg.Timeout},
		Registerer: reg,
	})
	refresher := collector.NewRefresher(client, collector.Config{
		SteamIDs:              cfg.SteamIDs,
		VanityNames:           cfg.VanityNames,
		IncludeFamilyLicenses: cfg.IncludeFamilyLicenses,
		PlayerInterval:        cfg.PlayerInterval,
		Prices:                cfg.Prices,
		StoreCountry:          cfg.StoreCountry,
		PriceInterval:         cfg.PriceInterval,
		Achievements:          cfg.Achievements,
	}, logger)
	reg.MustRegister(collector.New(refresher))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		refresher.Run(ctx)
	}()

	mux := http.NewServeMux()
	mux.Handle(metricsPath, promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		EnableOpenMetrics: true,
	}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !refresher.Ready() {
			http.Error(w, "waiting for the first successful refresh", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	if metricsPath != "/" {
		landing, err := web.NewLandingPage(web.LandingConfig{
			Name:        "Steam Web API Exporter",
			Description: "Prometheus exporter for the Steam Web API",
			Version:     version.Info(),
			Links: []web.LandingLinks{
				{Address: metricsPath, Text: "Metrics"},
				{Address: "/healthz", Text: "Health"},
				{Address: "/readyz", Text: "Readiness"},
			},
		})
		if err != nil {
			return err
		}
		mux.Handle("/", landing)
	}

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- web.ListenAndServe(server, webFlags, logger) }()

	select {
	case err := <-serveErr:
		stop()
		<-refreshDone
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := server.Shutdown(shutdownCtx)
	<-refreshDone
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return err
}
