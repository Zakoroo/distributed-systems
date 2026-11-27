package mr

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net"
	"net/http"
	"net/rpc"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

const fetchAttempts = 3

var partitionClient = &http.Client{Timeout: time.Second}
var transferClient = &http.Client{Timeout: 5 * time.Second}
var errReleased = errors.New("assignment released")
var errSuperseded = errors.New("attempt superseded")

// distributedWorkerConfig describes the worker's local storage and reachable endpoint.
type distributedWorkerConfig struct {
	Coordinator      string
	Advertise        string
	Directory        string
	ReduceGroupDelay time.Duration
}

type worker struct {
	linkMu      sync.Mutex
	unreachable bool
	config      distributedWorkerConfig
	mapf        func(string, string) []KeyValue
	reducef     func(string, []string) string
}

func checkWorker(address string) error {
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("invalid advertised address %q", address)
	}
	parsed, parseErr := url.Parse("http://" + address)
	if parseErr != nil || parsed.Host != address || parsed.User != nil {
		return fmt.Errorf("invalid advertised address %q", address)
	}
	return nil
}

func checkFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}

func endpoint(address, path string, values url.Values) string {
	return (&url.URL{Scheme: "http", Host: address, Path: path, RawQuery: values.Encode()}).String()
}

func partitionURL(source Location, partition int) string {
	return endpoint(source.Worker, "/partition", url.Values{"token": {source.Token}, "partition": {strconv.Itoa(partition)}})
}

func partitionAvailable(source Location, partition int) bool {
	response, err := partitionClient.Head(partitionURL(source, partition))
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// runDistributedWorker serves local partitions while repeatedly taking assignments.
// A lost coordinator connection is retried until the explicit Exit response.
func runDistributedWorker(listener net.Listener, config distributedWorkerConfig, mapf func(string, string) []KeyValue, reducef func(string, []string) string) error {
	if checkWorker(config.Coordinator) != nil || checkWorker(config.Advertise) != nil || config.Directory == "" || config.ReduceGroupDelay < 0 {
		return errors.New("worker needs valid coordinator and advertised addresses, a directory, and a nonnegative delay")
	}
	if err := os.MkdirAll(config.Directory, 0700); err != nil {
		return err
	}
	w := &worker{config: config, mapf: mapf, reducef: reducef}
	mux := http.NewServeMux()
	mux.HandleFunc("/partition", w.servePartition)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	defer server.Close()
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("serve partitions: %v", err)
		}
	}()
	log.Printf("worker serving partitions at %s", config.Advertise)

	for {
		var assignment DistributedAssignment
		key, err := token()
		if err != nil {
			return err
		}
		w.request("Fetch", &FetchArgs{Worker: config.Advertise, RequestID: key}, &assignment)
		switch assignment.Action {
		case Wait:
			time.Sleep(200 * time.Millisecond)
		case Exit:
			log.Print("coordinator confirmed job complete")
			return nil
		case Map, Reduce:
			if err := w.execute(assignment); err != nil && err != errReleased && err != errSuperseded {
				log.Printf("%s task %d: %v", assignment.Action, assignment.Attempt.Task, err)
			}
		default:
			return fmt.Errorf("unknown assignment %q", assignment.Action)
		}
	}
}

func (w *worker) servePartition(out http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		http.Error(out, "GET or HEAD required", http.StatusMethodNotAllowed)
		return
	}
	key := request.URL.Query().Get("token")
	id, err := strconv.Atoi(request.URL.Query().Get("partition"))
	if !validToken(key) || err != nil || id < 0 {
		http.NotFound(out, request)
		return
	}
	http.ServeFile(out, request, partitionFile(filepath.Join(w.config.Directory, "map-"+key), id))
}

// rpc observes link changes even while the worker is still computing.
func (w *worker) rpc(method string, args, reply interface{}) error {
	err := callDistributed(w.config.Coordinator, method, args, reply)
	_, serverError := err.(rpc.ServerError)
	offline := err != nil && !serverError
	w.linkMu.Lock()
	defer w.linkMu.Unlock()
	if offline != w.unreachable {
		if offline {
			log.Printf("coordinator at %s unreachable: %v", w.config.Coordinator, err)
		} else {
			log.Printf("reconnected to coordinator at %s", w.config.Coordinator)
		}
		w.unreachable = offline
	}
	return err
}

// request keeps the same RPC payload across retries so a finished result
// can still be submitted when the coordinator comes back.
func (w *worker) request(method string, args, reply interface{}) {
	pause := 200 * time.Millisecond
	for {
		err := w.rpc(method, args, reply)
		if err == nil {
			return
		}
		if _, ok := err.(rpc.ServerError); ok {
			log.Printf("coordinator %s: %v", method, err)
		}
		time.Sleep(pause)
		if pause < 1600*time.Millisecond {
			pause *= 2
		}
	}
}

func (w *worker) execute(a DistributedAssignment) error {
	dir, err := ioutil.TempDir(w.config.Directory, ".attempt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	report := &workProgress{attempt: a.Attempt}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.reportPeriodically(ctx, report)
	switch a.Action {
	case Map:
		err = w.runMap(a, dir)
	case Reduce:
		err = w.runReduce(a, dir, report)
	}
	if err != nil {
		return err
	}

	stop()
	var ignored struct{}
	_ = w.rpc("Progress", report.sample(), &ignored)
	var submitted SubmitReply
	w.request("Submit", &SubmitArgs{Attempt: a.Attempt}, &submitted)
	if !submitted.Accepted {
		if a.Action == Map {
			os.RemoveAll(filepath.Join(w.config.Directory, "map-"+a.Attempt.Token))
		}
		return errSuperseded
	}
	return nil
}

type workProgress struct {
	mu            sync.Mutex
	attempt       Attempt
	groups, total int
	start         time.Time
	elapsed       time.Duration
}

func (p *workProgress) sample() *ProgressArgs {
	p.mu.Lock()
	defer p.mu.Unlock()
	sample := &ProgressArgs{Attempt: p.attempt, Groups: p.groups, Total: p.total}
	sample.Elapsed = p.elapsed
	if sample.Elapsed == 0 && !p.start.IsZero() {
		sample.Elapsed = time.Since(p.start)
	}
	return sample
}

func (w *worker) reportPeriodically(ctx context.Context, p *workProgress) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var reply struct{}
			_ = w.rpc("Progress", p.sample(), &reply)
		}
	}
}

func (w *worker) runMap(a DistributedAssignment, dir string) error {
	address := endpoint(w.config.Coordinator, "/input", url.Values{"id": {strconv.Itoa(a.Attempt.Task)}})
	var body []byte
	for {
		response, err := transferClient.Get(address)
		if err != nil {
			var reply struct{}
			w.request("Progress", &ProgressArgs{Attempt: a.Attempt}, &reply)
			continue
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			return fmt.Errorf("fetch input: %s", response.Status)
		}
		body, err = ioutil.ReadAll(response.Body)
		response.Body.Close()
		if err == nil {
			break
		}
	}
	partitions := make([][]KeyValue, a.NReduce)
	for _, kv := range w.mapf(a.Name, string(body)) {
		id := ihash(kv.Key) % a.NReduce
		partitions[id] = append(partitions[id], kv)
	}
	for id, records := range partitions {
		if err := writeRecords(partitionFile(dir, id), records); err != nil {
			return err
		}
	}
	return os.Rename(dir, filepath.Join(w.config.Directory, "map-"+a.Attempt.Token))
}

func writeRecords(name string, records []KeyValue) error {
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

func readRecords(address string) ([]KeyValue, error) {
	response, err := partitionClient.Get(address)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch partition: %s", response.Status)
	}
	var records []KeyValue
	decoder := json.NewDecoder(response.Body)
	for {
		var record KeyValue
		err := decoder.Decode(&record)
		if err == io.EOF {
			return records, nil
		}
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
}

func (w *worker) fetchPartition(a DistributedAssignment, mapID int, source Location) ([]KeyValue, error) {
	for {
		var err error
		for attempt := 0; attempt < fetchAttempts; attempt++ {
			var records []KeyValue
			records, err = readRecords(partitionURL(source, a.Attempt.Task))
			if err == nil {
				return records, nil
			}
			if attempt+1 < fetchAttempts {
				time.Sleep(100 * time.Millisecond)
			}
		}
		log.Printf("partition %d from map %d unavailable at %s: %v", a.Attempt.Task, mapID, source.Worker, err)
		var reply MissingReply
		w.request("Missing", &MissingArgs{Attempt: a.Attempt, MapID: mapID, Source: source}, &reply)
		if reply.Released {
			return nil, errReleased
		}
	}
}

func (w *worker) runReduce(a DistributedAssignment, dir string, p *workProgress) error {
	var records []KeyValue
	for mapID, source := range a.Inputs {
		part, err := w.fetchPartition(a, mapID, source)
		if err != nil {
			return err
		}
		records = append(records, part...)
	}
	sort.Sort(ByKey(records))
	name := reduceOutput(dir)
	if err := w.writeReduction(name, records, p); err != nil {
		return err
	}
	return w.upload(a.Attempt, name)
}

func (w *worker) writeReduction(path string, records []KeyValue, p *workProgress) error {
	total := 0
	for i, record := range records {
		if i == 0 || records[i-1].Key != record.Key {
			total++
		}
	}
	p.mu.Lock()
	p.total, p.start = total, time.Now()
	p.mu.Unlock()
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
		p.mu.Lock()
		p.groups++
		if p.groups == p.total {
			p.elapsed = time.Since(p.start)
		}
		p.mu.Unlock()
	}
	err = writer.Flush()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

func (w *worker) upload(a Attempt, filename string) error {
	address := endpoint(w.config.Coordinator, "/output", url.Values{"id": {strconv.Itoa(a.Task)}, "token": {a.Token}, "worker": {a.Worker}})
	for {
		file, err := os.Open(filename)
		if err != nil {
			return err
		}
		req, err := http.NewRequest(http.MethodPut, address, file)
		if err != nil {
			file.Close()
			return err
		}
		if info, err := file.Stat(); err == nil {
			req.ContentLength = info.Size()
		}
		response, err := transferClient.Do(req)
		if err == nil {
			response.Body.Close()
			switch response.StatusCode {
			case http.StatusNoContent:
				return nil
			case http.StatusConflict:
				return errSuperseded
			default:
				return fmt.Errorf("upload reduce output: %s", response.Status)
			}
		}
		var reply struct{}
		w.request("Progress", &ProgressArgs{Attempt: a}, &reply)
	}
}
