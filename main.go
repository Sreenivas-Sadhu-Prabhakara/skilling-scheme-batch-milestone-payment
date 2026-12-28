// Command skilling-scheme-batch-milestone-payment is a per-batch milestone and
// tranche-payment reconciler for providers running government-funded skilling
// batches in India — Project Implementing Agencies and training partners under
// PMKVY / Skill India and under state skill missions.
//
// It answers one question: which tranche is stuck, and on which missing
// document. For every batch it holds the evidence the provider actually has
// (attendance, assessment, certification, placement), the tranche structure
// from the provider's own scheme profile, and every rupee received — and it
// reconciles expected against received, tranche by tranche, naming the exact
// document that is holding each one up.
//
// # It is not SDMS
//
// This tool is NOT connected to the Skill India Digital Hub / SDMS, to any
// state skill-mission MIS, or to any other portal. It holds no portal
// credentials and makes no outbound network connection of any kind. It
// maintains the provider's OWN parallel record. The portal remains the system
// of record for what has been uploaded, approved and released; nothing here is
// ever shown as uploaded or approved on a portal, only as what the provider
// recorded.
//
// # It asserts no unsourced tranche percentages
//
// Tranche splits and milestone definitions are scheme parameters, not
// constants: they differ by PMKVY edition and by state mission and they have
// changed across editions. Apart from the PMKVY 4.0 Short Term Training split
// (guidelines section 4.2, shipped unconfirmed), this tool ships milestone
// STRUCTURES with every share unset, and asks the operator to type each one in from the sanction
// order or guidelines that govern their own batch. Until a figure is confirmed
// against a document, every reconciliation that rests on it is stamped DRAFT.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine.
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
	data := flag.String("data", "./skilling-scheme-batch-milestone-payment-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("skilling-scheme-batch-milestone-payment: %v", err)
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
	out.Printf("Skilling-scheme batch milestone and payment reconciler")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; not connected to SDMS or any state MIS; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
