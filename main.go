// Command deposit-protected-commission-manager keeps a craft maker's bespoke
// commissions in one book: the scope both sides agreed, the price it was
// agreed at, the deposit taken to protect it, the stages the buyer signs off
// against a photograph, and an append-only ledger of every movement of money.
//
// It records and computes. It MOVES NO MONEY. No payment is taken, sent, held
// or verified by this tool; it cannot confirm that a deposit arrived, and it
// never claims to. A deposit is on the ledger because somebody typed it in,
// with the reference it carried so a human can match it against a statement.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, no payment gateway.
//
// No photograph is ever uploaded or stored. Each milestone carries a reference
// — a path or a note in the maker's own words — to where the photograph is
// kept.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./deposit-protected-commission-manager-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("deposit-protected-commission-manager: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("Deposit-protected commission manager")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere and no money moves; stop with Ctrl-C")
	for ref, problems := range store.Problems() {
		for _, problem := range problems {
			out.Printf("  CHECK     %s: %s", ref, problem)
		}
	}

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
