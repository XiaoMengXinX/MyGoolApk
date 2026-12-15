// sign-update signs the final installer in the format used by the NSGo appcast.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"log"
	"os"

	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

func main() {
	key, err := updatekey.ParseSecret(os.Getenv("NSGO_UPDATES_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(ed25519.Sign(key.Ed25519(), data)))
}
