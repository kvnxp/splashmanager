// Command splashrouter is the standalone API router binary: a thin wrapper
// over the routerd package. The SplashManager app normally runs the same
// daemon by re-executing itself with --splashrouter (see splash.
// RouterCtl.spawn); this binary exists for manual runs.
package main

import (
	"flag"
	"log"

	"splashmanager/routerd"
	"splashmanager/routerstate"
)

func main() {
	statePath := flag.String("state", routerstate.Path(), "router state file")
	dbPath := flag.String("db", routerd.DefaultDBPath(), "SQLite registry (read-only)")
	flag.Parse()
	if err := routerd.Run(*statePath, *dbPath); err != nil {
		log.Fatal(err)
	}
}
