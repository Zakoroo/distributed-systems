package main

//
// start a worker process, which is implemented
// in ../mr/worker.go. typically there will be
// multiple worker processes, talking to one coordinator.
//
// go run mrworker.go wc.so
//
// For a timeout demonstration, pass --slowdown=N after the plugin path.
//

import (
	"fmt"
	"log"
	"os"
	"plugin"
	"strconv"
	"strings"

	"6.5840/mr"
)

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "Usage: mrworker xxx.so [--slowdown=N]")
		os.Exit(1)
	}
	seconds := 0
	if len(os.Args) == 3 {
		value := strings.TrimPrefix(os.Args[2], "--slowdown=")
		var err error
		seconds, err = strconv.Atoi(value)
		if value == os.Args[2] || err != nil || seconds < 0 {
			log.Fatal("expected --slowdown=N with a nonnegative number of seconds")
		}
	}

	mapf, reducef := loadPlugin(os.Args[1])

	mr.WorkerWithSlowdown(mapf, reducef, seconds)
}

// load the application Map and Reduce functions
// from a plugin file, e.g. ../mrapps/wc.so
func loadPlugin(filename string) (func(string, string) []mr.KeyValue, func(string, []string) string) {
	p, err := plugin.Open(filename)
	if err != nil {
		log.Fatalf("cannot load plugin %v", filename)
	}
	xmapf, err := p.Lookup("Map")
	if err != nil {
		log.Fatalf("cannot find Map in %v", filename)
	}
	mapf := xmapf.(func(string, string) []mr.KeyValue)
	xreducef, err := p.Lookup("Reduce")
	if err != nil {
		log.Fatalf("cannot find Reduce in %v", filename)
	}
	reducef := xreducef.(func(string, []string) string)

	return mapf, reducef
}
