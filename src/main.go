package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"github.com/tupinumboor/go-http-log"
	"github.com/tupinumboor/go-logger"
)

var version = "dev"
var innPattern = regexp.MustCompile(`^[0-9]{12}$`)

func run() error {
	inn, device, password := os.Getenv("NPD_INN"), os.Getenv("NPD_DEVICE_ID"), os.Getenv("NPD_PASSWORD")
	if !innPattern.MatchString(inn) || device == "" || password == "" {
		return errors.New("NPD_INN (12 digits), NPD_DEVICE_ID and NPD_PASSWORD are required")
	}
	paymentType := os.Getenv("NPD_PAYMENT_TYPE")
	if paymentType == "" {
		paymentType = "WIRE"
	}
	if paymentType != "WIRE" && paymentType != "CASH" {
		return errors.New("NPD_PAYMENT_TYPE must be WIRE or CASH")
	}
	const npdHost = "lknpd.nalog.ru"
	const npdAPIPath = "/api/v1"
	gateway := &gateway{
		base: "https://" + npdHost + npdAPIPath,
		inn:  inn, device: device, password: password, paymentType: paymentType,
		client: httplog.Client(&http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				TLSHandshakeTimeout: 10 * time.Second,
				DisableKeepAlives:   true,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
			httplog.WithPaths(npdHost,
				npdAPIPath+"/auth/lkfl",
				npdAPIPath+"/income",
				npdAPIPath+"/incomes",
				npdAPIPath+"/cancel",
			),
			httplog.WithRoutes(npdHost, "GET "+npdAPIPath+"/receipt/{inn}/{id}/json"),
		),
	}
	server := &http.Server{
		Handler: gateway.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 50 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	listener, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	done := make(chan error, 1)
	logger.Info("Started npd-gateway (version=%s)", version)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		logger.Info("Stopped npd-gateway (version=%s)", version)
		return nil
	}
}

func main() {
	if err := run(); err != nil {
		logger.Error("%v", err)
		os.Exit(1)
	}
}
