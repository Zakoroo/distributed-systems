package worker

import (
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"6.5840/mr"
	"6.5840/mr/internal/transport"
)

const fetchAttempts = 3

var partitionClient = &http.Client{Timeout: time.Second}
var transferClient = &http.Client{Timeout: 5 * time.Second}

// servePartition answers GET downloads and HEAD probes for published local maps.
// The attempt token and partition index determine the path under the worker directory.
func (w *worker) servePartition(out http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		http.Error(out, "GET or HEAD required", http.StatusMethodNotAllowed)
		return
	}
	key := request.URL.Query().Get("token")
	id, err := strconv.Atoi(request.URL.Query().Get("partition"))
	if !transport.ValidToken(key) || err != nil || id < 0 {
		http.NotFound(out, request)
		return
	}
	http.ServeFile(out, request, partitionPath(filepath.Join(w.config.Directory, "map-"+key), id))
}

// downloadInput fetches a map input from the coordinator by task ID.
func (w *worker) downloadInput(attempt mr.Attempt) ([]byte, error) {
	address := transport.URL(w.config.Coordinator, "/input", url.Values{"id": {strconv.Itoa(attempt.TaskID)}})
	for {
		response, err := transferClient.Get(address)
		if err != nil {
			var reply struct{}
			w.client.request("Progress", &mr.ProgressArgs{Attempt: attempt}, &reply)
			continue
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			return nil, fmt.Errorf("fetch input: %s", response.Status)
		}
		body, err := ioutil.ReadAll(response.Body)
		response.Body.Close()
		if err == nil {
			return body, nil
		}
	}
}

// readRecords downloads and decodes one map partition.
func readRecords(address string) ([]mr.KeyValue, error) {
	response, err := partitionClient.Get(address)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch partition: %s", response.Status)
	}
	var records []mr.KeyValue
	decoder := json.NewDecoder(response.Body)
	for {
		var record mr.KeyValue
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

// fetchPartition retries a download before asking the coordinator to check the
// recorded map source. If the coordinator releases the attempt, the worker can fetch new work.
func (w *worker) fetchPartition(a mr.Assignment, mapID int, source mr.Location) ([]mr.KeyValue, error) {
	for {
		var err error
		for attempt := 0; attempt < fetchAttempts; attempt++ {
			var records []mr.KeyValue
			records, err = readRecords(transport.PartitionURL(source, a.Attempt.TaskID))
			if err == nil {
				return records, nil
			}
			if attempt+1 < fetchAttempts {
				time.Sleep(100 * time.Millisecond)
			}
		}
		log.Printf("partition %d from map %d unavailable at %s: %v", a.Attempt.TaskID, mapID, source.Worker, err)
		var reply mr.MissingReply
		w.client.request("Missing", &mr.MissingArgs{Attempt: a.Attempt, MapID: mapID, Source: source}, &reply)
		if reply.Released {
			return nil, errReleased
		}
	}
}

// upload sends a reduce result to the coordinator’s attempt-specific staging path.
// It reopens the same local file on a transport retry and stops if the attempt is stale.
func (w *worker) upload(a mr.Attempt, filename string) error {
	address := transport.URL(w.config.Coordinator, "/output", url.Values{"id": {strconv.Itoa(a.TaskID)}, "token": {a.Token}, "worker": {a.Worker}})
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
		w.client.request("Progress", &mr.ProgressArgs{Attempt: a}, &reply)
	}
}

// partitionPath returns the path dir/partition-N.json for partition N.
// The mapper writes it in the attempt directory. The worker serves it from
// the published map directory.
func partitionPath(dir string, partition int) string {
	return filepath.Join(dir, fmt.Sprintf("partition-%d.json", partition))
}

// localReduceOutputPath returns dir/output, the path where a reducer stages its result.
// The reducer uploads this file to the coordinator after closing it.
func localReduceOutputPath(dir string) string {
	return filepath.Join(dir, "output")
}
