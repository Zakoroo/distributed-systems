package worker

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"time"

	"6.5840/mr"
)

// runMap downloads one input, calls the plugin, and writes one JSON file per
// reducer. It renames the attempt directory only after every partition is closed.
func (w *worker) runMap(a mr.Assignment, dir string) error {
	body, err := w.downloadInput(a.Attempt)
	if err != nil {
		return err
	}
	partitions := make([][]mr.KeyValue, a.NReduce)
	for _, kv := range w.mapf(a.Name, string(body)) {
		id := ihash(kv.Key) % a.NReduce
		partitions[id] = append(partitions[id], kv)
	}
	for id, records := range partitions {
		if err := writeRecords(partitionPath(dir, id), records); err != nil {
			return err
		}
	}
	return os.Rename(dir, filepath.Join(w.config.Directory, "map-"+a.Attempt.Token))
}

// writeRecords writes a partition as a stream of JSON records and closes the file.
func writeRecords(name string, records []mr.KeyValue) error {
	file, err := os.Create(name)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	encoder := json.NewEncoder(writer)
	for _, record := range records {
		if err := encoder.Encode(record); err != nil {
			file.Close()
			return err
		}
	}
	err = writer.Flush()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

// runReduce fetches the assigned partitions, sorts by key, and uploads the
// closed output file. The coordinator publishes it after Submit.
func (w *worker) runReduce(a mr.Assignment, dir string, p *workProgress) error {
	var records []mr.KeyValue
	for mapID, source := range a.Inputs {
		part, err := w.fetchPartition(a, mapID, source)
		if err != nil {
			return err
		}
		records = append(records, part...)
	}
	sort.Sort(ByKey(records))
	name := localReduceOutputPath(dir)
	if err := w.writeReduction(name, records, p); err != nil {
		return err
	}
	return w.upload(a.Attempt, name)
}

// writeReduction emits one result per distinct key. Each key group counts
// as one progress increment.
func (w *worker) writeReduction(path string, records []mr.KeyValue, p *workProgress) error {
	totalIncrements := 0
	for i, record := range records {
		if i == 0 || records[i-1].Key != record.Key {
			totalIncrements++
		}
	}
	p.begin(totalIncrements)
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	for i := 0; i < len(records); {
		key := records[i].Key
		var values []string
		for i < len(records) && records[i].Key == key {
			values = append(values, records[i].Value)
			i++
		}
		if w.config.ReduceGroupDelay > 0 {
			time.Sleep(w.config.ReduceGroupDelay)
		}
		if _, err := fmt.Fprintf(writer, "%s %s\n", key, w.reducef(key, values)); err != nil {
			file.Close()
			return err
		}
		p.advance()
	}
	err = writer.Flush()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

// ByKey sorts intermediate records by key.
type ByKey []mr.KeyValue

// Len returns the number of records to sort.
func (a ByKey) Len() int { return len(a) }

// Swap exchanges two records in place.
func (a ByKey) Swap(i, j int) { a[i], a[j] = a[j], a[i] }

// Less reports whether record i's key sorts before record j's key.
func (a ByKey) Less(i, j int) bool { return a[i].Key < a[j].Key }

// ihash returns a nonnegative FNV-1a hash of key. Mappers take it modulo
// the number of reducers so the same key always goes to the same partition.
func ihash(key string) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() & 0x7fffffff)
}
