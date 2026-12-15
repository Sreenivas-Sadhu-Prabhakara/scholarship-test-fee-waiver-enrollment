// Command scholarship-test-fee-waiver-enrollment runs a coaching centre's
// scholarship-cum-admission test end to end: configure the paper and the rank
// bands, key in the marks, rank the candidates under a tie rule that is
// written down before the test rather than decided afterwards, assign each
// rank band's fee waiver, and convert a scorer into an enrolment with the
// agreed fee locked onto the record.
//
// The thing this tool is built around: a fee agreed with a family is agreed.
// It is snapshotted onto an append-only enrolment entry — score, rank, tie
// note, band, waiver percentage, full fee, waiver, amount payable, and the
// version and fingerprint of the configuration that produced them — and it is
// never recomputed from the current configuration. A centre that rewrites its
// rank bands in March changes what April's candidates are offered. It does not
// change one paisa of what a family agreed to in January.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, no portal.
//
// The data file holds names, dates of birth, guardians' contact numbers and
// marks of children. It is written owner-only and goes nowhere.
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
	data := flag.String("data", "./scholarship-test-fee-waiver-enrollment-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("scholarship-test-fee-waiver-enrollment: %v", err)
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

	// Nothing about a candidate is ever logged: no name, no roll number, no
	// mark. The startup lines below are the whole of this tool's output.
	out := log.New(os.Stdout, "", 0)
	out.Printf("Scholarship test to fee waiver and enrolment engine")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
