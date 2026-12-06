// Command olonghon-stack serves the PostgreSQL-backed sandbox and its recovery worker.
package main

import (
	"log"
	"os"

	"github.com/ponickkhan/olonghon/internal/stackcli"
)

func main() {
	if err := stackcli.Run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
