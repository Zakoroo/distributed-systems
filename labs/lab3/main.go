package main

import (
	"log"

	"github.com/Zakoroo/distributed-systems/labs/lab3/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		log.Fatalf("command error: %v", err)
	}
}
