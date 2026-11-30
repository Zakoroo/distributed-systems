package coordinator

import (
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"6.5840/mr"
	checkpointfile "6.5840/mr/internal/checkpoint"
	"6.5840/mr/internal/transport"
)

func newTestCoordinator(t *testing.T, count int) *Coordinator {
	t.Helper()
	root := t.TempDir()
	input := filepath.Join(root, "input.txt")
	if err := ioutil.WriteFile(input, []byte("one two"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := openCoordinator(filepath.Join(root, "job"), []string{input}, count, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func fetchTest(t *testing.T, c *Coordinator, worker string) mr.Assignment {
	t.Helper()
	var result mr.Assignment
	key, err := transport.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Fetch(&mr.FetchArgs{Worker: worker, RequestID: key}, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func submitTest(t *testing.T, c *Coordinator, attempt mr.Attempt, accepted bool) {
	t.Helper()
	var reply mr.SubmitReply
	if err := c.Submit(&mr.SubmitArgs{Attempt: attempt}, &reply); err != nil || reply.Accepted != accepted {
		t.Fatalf("submit %+v: accepted %v, error %v", attempt, reply.Accepted, err)
	}
}

func uploadTest(t *testing.T, c *Coordinator, a mr.Attempt, body string) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPut, "/output?id=0&token="+a.Token+"&worker="+url.QueryEscape(a.Worker), strings.NewReader(body))
	output := httptest.NewRecorder()
	c.receiveOutput(output, request)
	if output.Code != http.StatusNoContent {
		t.Fatalf("upload returned %d: %s", output.Code, output.Body)
	}
}

// TestRestart accepts an old map result and replays both sides of the reduce rename.
func TestRestart(t *testing.T) {
	for _, renamed := range []bool{false, true} {
		name := "staged"
		if renamed {
			name = "renamed"
		}
		t.Run(name, func(t *testing.T) {
			c := newTestCoordinator(t, 1)
			a := fetchTest(t, c, "127.0.0.1:1")
			resumed, err := openCoordinator(c.dir, nil, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			var repeated mr.Assignment
			if err := resumed.Fetch(&mr.FetchArgs{Worker: a.Attempt.Worker, RequestID: a.Attempt.RequestID}, &repeated); err != nil || repeated.Attempt.Token != a.Attempt.Token {
				t.Fatalf("retry after a lost fetch reply failed to recover its assignment: %+v, %v", repeated, err)
			}
			if fetchTest(t, resumed, "127.0.0.1:2").Action != mr.Wait {
				t.Fatal("restart duplicated a live map")
			}
			submitTest(t, resumed, a.Attempt, true)
			reduce := fetchTest(t, resumed, "127.0.0.1:2")
			uploadTest(t, resumed, reduce.Attempt, "one 1\n")
			next := resumed.state.clone()
			next.Pending = &reduce.Attempt
			if err := resumed.commit(next); err != nil {
				t.Fatal(err)
			}
			if renamed {
				if err := os.Rename(resumed.stagedUploadPath(reduce.Attempt), resumed.finalOutputPath(0)); err != nil {
					t.Fatal(err)
				}
			}
			finished, err := openCoordinator(c.dir, nil, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			submitTest(t, finished, reduce.Attempt, true)
			if fetchTest(t, finished, "127.0.0.1:2").Action != mr.Exit {
				t.Fatal("recovered job did not finish")
			}
			output, err := ioutil.ReadFile(finished.finalOutputPath(0))
			if err != nil || string(output) != "one 1\n" {
				t.Fatalf("unexpected output %q: %v", output, err)
			}
		})
	}
}

// TestCorruptCheckpointDoesNotStartOver protects existing work on a bad restart.
func TestCorruptCheckpointDoesNotStartOver(t *testing.T) {
	c := newTestCoordinator(t, 1)
	if err := checkpointfile.Save(c.checkpointPath(), checkpoint{}); err != nil {
		t.Fatal(err)
	}
	bad, err := ioutil.ReadFile(c.checkpointPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openCoordinator(c.dir, c.state.Inputs, 1, nil); err == nil {
		t.Fatal("invalid checkpoint accepted")
	}
	saved, err := ioutil.ReadFile(c.checkpointPath())
	if err != nil || string(saved) != string(bad) {
		t.Fatalf("checkpoint was modified: %q, %v", saved, err)
	}
}

// TestMissingReissuesOnlyTheLostMap leaves an unaffected reducer assigned.
func TestMissingReissuesOnlyTheLostMap(t *testing.T) {
	c := newTestCoordinator(t, 2)
	old := fetchTest(t, c, "127.0.0.1:1")
	submitTest(t, c, old.Attempt, true)
	first := fetchTest(t, c, "127.0.0.1:2")
	second := fetchTest(t, c, "127.0.0.1:3")
	args := &mr.MissingArgs{Attempt: first.Attempt, MapID: 0, Source: first.Inputs[0]}
	var failed mr.MissingReply
	if err := c.Missing(args, &failed); err != nil || !failed.Released {
		t.Fatalf("missing partition was not released: %+v, %v", failed, err)
	}
	mapRetry := fetchTest(t, c, "127.0.0.1:2")
	if mapRetry.Action != mr.Map || mapRetry.Attempt.TaskID != old.Attempt.TaskID || mapRetry.Attempt.Token == old.Attempt.Token {
		t.Fatalf("expected a fresh map attempt, got %+v", mapRetry)
	}
	if assignment := fetchTest(t, c, "127.0.0.1:4"); assignment.Action != mr.Wait {
		t.Fatalf("duplicate recovery: %+v", assignment)
	}
	submitTest(t, c, old.Attempt, false)
	if !c.state.eligible(second.Attempt) {
		t.Fatal("unaffected reducer lost its assignment")
	}
	submitTest(t, c, mapRetry.Attempt, true)
	reduceRetry := fetchTest(t, c, "127.0.0.1:4")
	if reduceRetry.Action != mr.Reduce || reduceRetry.Attempt.TaskID != first.Attempt.TaskID || reduceRetry.Inputs[0].Token != mapRetry.Attempt.Token {
		t.Fatalf("expected reducer to use replacement map: %+v", reduceRetry)
	}
}

// TestSpeculationPrefersTheLongestSlowAttempt ensures a second copy can only
// start after ordinary work has been assigned and healthy attempts are spared.
func TestSpeculationPrefersTheLongestSlowAttempt(t *testing.T) {
	c := newTestCoordinator(t, 3)
	m := fetchTest(t, c, "127.0.0.1:1")
	submitTest(t, c, m.Attempt, true)
	c.reduceRates = []float64{90, 100}
	first := fetchTest(t, c, "127.0.0.1:1")
	second := fetchTest(t, c, "127.0.0.1:2")
	for _, a := range []mr.Assignment{first, second} {
		p := mr.ProgressArgs{Attempt: a.Attempt, CompletedIncrements: 20, TotalIncrements: 100, Elapsed: 2 * time.Second}
		if a.Attempt.TaskID == second.Attempt.TaskID {
			p.TotalIncrements = 200
		}
		if err := c.Progress(&p, &struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	third := fetchTest(t, c, "127.0.0.1:3")
	if third.Attempt.TaskID != 2 {
		t.Fatalf("ordinary task was skipped: %+v", third)
	}
	p := mr.ProgressArgs{Attempt: third.Attempt, CompletedIncrements: 180, TotalIncrements: 500, Elapsed: 2 * time.Second}
	if err := c.Progress(&p, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	copy := fetchTest(t, c, "127.0.0.1:4")
	if copy.Action != mr.Reduce || copy.Attempt.TaskID != second.Attempt.TaskID || copy.Attempt.Token == second.Attempt.Token {
		t.Fatalf("expected a backup for the longest slow task, got %+v", copy)
	}
	if !c.state.eligible(second.Attempt) || fetchTest(t, c, "127.0.0.1:5").Action != mr.Wait {
		t.Fatal("speculation displaced the original or exceeded its cap")
	}
}
