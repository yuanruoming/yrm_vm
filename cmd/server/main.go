package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"yrm_vm/internal/api"
	"yrm_vm/internal/auth"
	"yrm_vm/internal/db"
	"yrm_vm/internal/version"
	"yrm_vm/internal/virt"
	"yrm_vm/web"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// healthcheck is run by Docker inside the container (`yrm_vm healthcheck`).
func healthcheck(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "unhealthy:", err)
		return 1
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/api/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, "unhealthy:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "unhealthy:", resp.Status)
		return 1
	}
	return 0
}

func main() {
	addr := envOr("LISTEN_ADDR", ":10445")
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(addr))
	}
	dataDir := envOr("DATA_DIR", "./data")

	store, err := db.Open(dataDir)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer store.Close()
	dist, err := web.DistFS()
	if err != nil {
		log.Fatalf("load the embedded page: %v", err)
	}

	socket := envOr("LIBVIRT_SOCKET", "/var/run/libvirt/libvirt-sock")
	isoDir := os.Getenv("ISO_DIR")
	if isoDir != "" {
		isoDir = path.Clean(isoDir)
	}
	var host *virt.Host
	app := api.New(store, auth.NewManager(store), dist, func(changed func()) api.Host {
		host = virt.New(socket, isoDir, filepath.Join(dataDir, "exports"), changed)
		go host.Prepare()
		return host
	})
	srv := &http.Server{Addr: addr, Handler: app, ReadHeaderTimeout: 10 * time.Second}
	srv.RegisterOnShutdown(app.Close)

	go func() {
		log.Printf("yrm_vm %s listening on %s (data=%s)", version.Short(), addr, dataDir)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	host.Close() // Docker waits 10 seconds in all
}
