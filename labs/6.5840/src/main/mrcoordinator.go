package main

import (
	"errors"
	"flag"
	"log"
	"os"

	"6.5840/mr/coordinator"
)

func main() {
	if err := coordinator.RunCoordinator(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}
