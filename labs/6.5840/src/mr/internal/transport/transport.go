// Package transport shares endpoint checks and partition URLs.
package transport

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"6.5840/mr"
)

var partitionClient = &http.Client{Timeout: time.Second}

// NewToken generates an ID for a job, fetch request, or task attempt.
func NewToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// ValidToken checks the format before an identifier is used in a local path.
func ValidToken(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

// ValidateEndpoint validates an endpoint that another process can dial.
func ValidateEndpoint(address string) error {
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || host == "" || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("expected host:port with a port from 1 to 65535, got %q", address)
	}
	parsed, parseErr := url.Parse("http://" + address)
	if parseErr != nil || parsed.Host != address || parsed.User != nil {
		return fmt.Errorf("invalid TCP address %q", address)
	}
	return nil
}

// ValidateBind checks a TCP bind address, allowing an empty host for all interfaces.
func ValidateBind(address string) error {
	_, port, err := net.SplitHostPort(address)
	number, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || number < 1 || number > 65535 {
		return fmt.Errorf("expected a TCP address with a port from 1 to 65535, got %q", address)
	}
	return nil
}

// URL builds a node URL and encodes the query values.
func URL(address, path string, values url.Values) string {
	return (&url.URL{Scheme: "http", Host: address, Path: path, RawQuery: values.Encode()}).String()
}

// PartitionURL addresses one reducer’s partition from a particular map attempt.
func PartitionURL(source mr.Location, partition int) string {
	return URL(source.Worker, "/partition", url.Values{"token": {source.Token}, "partition": {strconv.Itoa(partition)}})
}

// PartitionAvailable probes the mapper without downloading the partition body.
func PartitionAvailable(source mr.Location, partition int) bool {
	response, err := partitionClient.Head(PartitionURL(source, partition))
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusOK
}
