// Command fvpn-dns-relay links the exit policy adapter and one AdGuard Home.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/internal/dnsrelay"
	"github.com/TED-H-com/Freedom-VPN/pkg/buildinfo"
)

func main() {
	file := flag.String("config", "/etc/fvpn-dns-relay/relay.json", "absolute path to relay configuration")
	check := flag.Bool("check-config", false, "validate files and endpoints without opening sockets")
	version := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *version {
		fmt.Println(buildinfo.Line("fvpn-dns-relay"))
		return
	}
	r, err := dnsrelay.Load(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "DNS relay:", err)
		os.Exit(1)
	}
	if *check {
		fmt.Println("DNS relay configuration OK")
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := r.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "DNS relay:", err)
		os.Exit(1)
	}
}
