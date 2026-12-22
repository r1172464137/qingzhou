//go:build panelui

// The two-service Compose deployment keeps the same origin for panel and API.
package main

import (
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"go-backend/internal/panelui"
)

func main() {
	target := &url.URL{Scheme: "http", Host: "backend:6365"}
	api := &httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
		req.SetURL(target)
		req.Out.Host = req.In.Host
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
	log.Fatal(server.ListenAndServe())
}
