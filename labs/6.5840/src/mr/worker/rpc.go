package worker

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/rpc"
	"sync"
	"time"
)

// callRPC opens one TCP connection, upgrades it to Go RPC over HTTP,
// and bounds both dialing and the subsequent call with timeouts.
func callRPC(address, method string, args, reply interface{}) error {
	const timeout = 2 * time.Second
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.0\r\n\r\n", rpc.DefaultRPCPath); err != nil {
		return err
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("RPC upgrade: %s", response.Status)
	}
	client := rpc.NewClient(conn)
	defer client.Close()
	return client.Call("Coordinator."+method, args, reply)
}

// coordinatorClient retries RPCs and logs when the connection changes.
type coordinatorClient struct {
	address     string
	mu          sync.Mutex
	unreachable bool
}

// rpc observes link changes even while the worker is still computing.
func (c *coordinatorClient) rpc(method string, args, reply interface{}) error {
	err := callRPC(c.address, method, args, reply)
	_, serverError := err.(rpc.ServerError)
	offline := err != nil && !serverError
	c.mu.Lock()
	defer c.mu.Unlock()
	if offline != c.unreachable {
		if offline {
			log.Printf("coordinator at %s unreachable: %v", c.address, err)
		} else {
			log.Printf("reconnected to coordinator at %s", c.address)
		}
		c.unreachable = offline
	}
	return err
}

// request keeps the same RPC payload across retries so a finished result
// can still be submitted when the coordinator comes back.
func (c *coordinatorClient) request(method string, args, reply interface{}) {
	pause := 200 * time.Millisecond
	for {
		err := c.rpc(method, args, reply)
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
