//go:build ignore

// Built offline with the player's Korean live prompt sources.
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
			Ko        string
			History   []string
			PandaLive bool `json:"panda_live"`
		}{History: []string{}}
		if err := in.Decode(&row); err != nil {
			if err == io.EOF {
				return
			}
			log.Fatal(err)
		}
		prompt, temperature := hyMTLivePrompt("简体中文", row.History, row.Ko, row.PandaLive)
		if temperature != 0 {
			log.Fatalf("row %d did not match Korean live mode", i)
		}
		if err := out.Encode(prompt); err != nil {
			log.Fatal(err)
		}
	}
}
