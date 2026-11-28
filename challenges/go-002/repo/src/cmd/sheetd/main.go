// Command sheetd serves one in-memory sheet over HTTP.
//
//	sheetd -addr :8080 -load budget.csv
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"example.com/sheetd/src"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	load := flag.String("load", "", "CSV file to load into A1 at start")
	flag.Parse()

	wb := sheetd.New()
	if *load != "" {
		f, err := os.Open(*load)
		if err != nil {
			log.Fatal(err)
		}
		err = wb.ImportCSV(f, "A1")
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           wb.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("sheetd listening on %s", *addr)
	log.Fatal(srv.ListenAndServe())
}
