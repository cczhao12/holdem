package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"holdem/internal/app"
)

func main() {
	port := os.Getenv("POKER_PORT")
	if port == "" {
		port = "28083"
	}

	room := app.NewRoom()
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           app.NewMux(room),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("德州牌桌已启动，监听端口 %s", port)
	for _, ip := range lanIPs() {
		log.Printf("局域网访问：http://%s:%s/", ip, port)
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func lanIPs() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil {
				continue
			}
			out = append(out, ip.String())
		}
	}
	return out
}
