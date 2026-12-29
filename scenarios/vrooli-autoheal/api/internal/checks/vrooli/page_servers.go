package vrooli

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/peerrecord"
)

// A pageServer is a running app's interface server.
type pageServer struct {
	Name string
	Port int
}

// runningPageServers lists the apps that run now and have pages, from the
// records their lifecycle publishes. unread names records nobody could read.
func runningPageServers(home string) (servers []pageServer, unread []string, err error) {
	files, err := os.ReadDir(filepath.Dir(peerrecord.Path(home, "any")))
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		name, isRecord := strings.CutSuffix(file.Name(), ".json")
		if !isRecord {
			continue
		}
		record, err := peerrecord.Read(home, name)
		switch {
		case errors.Is(err, os.ErrNotExist):
			// Its process is gone.
		case err != nil:
			unread = append(unread, name)
		case record.Ports["ui"] > 0:
			servers = append(servers, pageServer{Name: name, Port: record.Ports["ui"]})
		}
	}
	return servers, unread, nil
}

// networkAddresses are the addresses at which other devices reach this
// computer. A connection to one of them, also from here, does not count as made
// at this computer.
func networkAddresses() ([]string, error) {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, address := range all {
		if network, ok := address.(*net.IPNet); ok && network.IP.IsGlobalUnicast() {
			out = append(out, network.IP.String())
		}
	}
	return out, nil
}

const (
	networkAskTimeout = 12 * time.Second
	// An answer is read only as far as telling whose it is takes.
	networkAnswerLimit = 64 << 10
	networkAsksAtOnce  = 8
)

var (
	errNotOnNetwork = errors.New("not reachable from the network")
	errNoAnswer     = errors.New("no answer")
)

// networkCaller asks page servers as a device in the network that claims to be
// this computer. Only the connection's own address gives it away, which is
// what a page server has to pass on.
type networkCaller struct {
	addresses func() ([]string, error)
}

type networkAnswer struct {
	Status int
	Header http.Header
	Body   []byte
}

// get reads path. The error is errNotOnNetwork, errNoAnswer or a failure to
// learn the addresses, and never quotes what an app said.
func (n networkCaller) get(ctx context.Context, server pageServer, path string) (networkAnswer, error) {
	addresses, err := n.addresses()
	if err != nil {
		return networkAnswer{}, fmt.Errorf("network addresses: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, networkAskTimeout)
	defer cancel()
	port := strconv.Itoa(server.Port)
	for _, address := range addresses {
		target := net.JoinHostPort(address, port)
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", target)
		if err != nil {
			if ctx.Err() != nil {
				return networkAnswer{}, errNoAnswer
			}
			continue
		}
		_ = conn.Close()
		// Some apps speak only https on the network. They hang up on plain
		// http or call it a bad request.
		plain, err := read(ctx, "http://"+target+path, "localhost:"+port)
		if err == nil && plain.Status != http.StatusBadRequest {
			return plain, nil
		}
		if secure, secureErr := read(ctx, "https://"+target+path, "localhost:"+port); secureErr == nil {
			return secure, nil
		}
		if err == nil {
			return plain, nil
		}
		return networkAnswer{}, errNoAnswer
	}
	return networkAnswer{}, errNotOnNetwork
}

func read(ctx context.Context, url, host string) (networkAnswer, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return networkAnswer{}, err
	}
	request.Host = host
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			// The address is this computer's own, its certificate names none
			// of the numbers asked for, and nothing secret is sent.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return networkAnswer{}, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, networkAnswerLimit))
	return networkAnswer{Status: response.StatusCode, Header: response.Header, Body: body}, err
}

// askEach calls ask for every server, a few at a time, and returns the names
// for which it reported each verdict, in order.
func askEach[V comparable](servers []pageServer, ask func(pageServer) V) map[V][]string {
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		found  = map[V][]string{}
		places = make(chan struct{}, networkAsksAtOnce)
	)
	for _, server := range servers {
		wg.Add(1)
		places <- struct{}{}
		go func() {
			defer func() { <-places; wg.Done() }()
			verdict := ask(server)
			mu.Lock()
			defer mu.Unlock()
			found[verdict] = append(found[verdict], server.Name)
		}()
	}
	wg.Wait()
	for _, names := range found {
		slices.Sort(names)
	}
	return found
}
