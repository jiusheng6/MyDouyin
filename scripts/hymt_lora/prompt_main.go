//go:build ignore

// Built explicitly with a temporary copy of internal/aisub/hymt_korean.go.
package main

import (
	"encoding/json"
	"io"
	"log"
	"os"
)

func main() {
	in := json.NewDecoder(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for i := 1; ; i++ {
		row := struct {
			Ko      string
			History []string
		}{History: []string{}}
		if err := in.Decode(&row); err != nil {
			if err == io.EOF {
				return
			}
			log.Fatal(err)
		}
		prompt, temperature := hyMTPrompt("简体中文", row.History, row.Ko)
		if temperature != 0 {
			log.Fatalf("row %d did not match Korean live mode", i)
		}
		if err := out.Encode(prompt); err != nil {
			log.Fatal(err)
		}
	}
}
