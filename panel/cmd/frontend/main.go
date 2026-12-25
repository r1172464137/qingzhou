//go:build panelui

// The two-service Compose deployment keeps the same origin for panel and API.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os/signal"
	"syscall"
	"time"

	"go-backend/internal/panelui"
)

func main() {
	target := &url.URL{Scheme: "http", Host: "backend:6365"}
	api := &httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
		req.SetURL(target)
		req.Out.Host = req.In.Host
		// Behind a proxy only this header still has the client's address.
		req.Out.Header["X-Forwarded-For"] = req.In.Header["X-Forwarded-For"]
		req.SetXForwarded()
		ip, _, _ := net.SplitHostPort(req.In.RemoteAddr)
		req.Out.Header.Set("X-Real-IP", ip)
	}}
	handler, err := panelui.New(api)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              ":80",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		log.Print(err)
	}
}
