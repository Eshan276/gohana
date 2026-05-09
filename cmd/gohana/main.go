package main

import (
	"flag"
	"fmt"
	"os"

	"gohana/internal/catalog"
	"gohana/internal/repl"
	"gohana/internal/session"
	"gohana/internal/wire"
)

func main() {
	mode := flag.String("mode", "repl", "repl | serve | bench")
	addr := flag.String("addr", ":7878", "TCP listen address (serve mode)")
	scale := flag.Float64("sf", 0.1, "TPC-H scale factor (bench mode)")
	pgConn := flag.String("pg", "", "Postgres conn string (bench mode); empty = skip Postgres")
	flag.Parse()

	switch *mode {
	case "repl":
		cat := catalog.New()
		sess := session.New(cat)
		if err := repl.Run(os.Stdin, os.Stdout, sess); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "serve":
		cat := catalog.New()
		if err := wire.Serve(*addr, cat); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "bench":
		// The TPC-H benchmark driver is wired in a follow-up commit.
		fmt.Fprintln(os.Stderr, "bench mode not yet wired up in this build")
		_ = scale
		_ = pgConn
		os.Exit(2)
	default:
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		os.Exit(2)
	}
}
