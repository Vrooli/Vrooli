package foldercarry

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/vrooli/api-core/folders"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// peerPort is asked for first, so a person who has to open a port can open one
// that stays the same.
const peerPort = 47615

const peerRoute = "/folders/"

var errStranger = errors.New("not the computer that was named")

// peerServer accepts direct connections from the nodes named in open orders.
type peerServer struct {
	http *http.Server
	port int
	host string
}

// listenIfNeeded listens while an order names another node, and not otherwise.
func (c *Carrier) listenIfNeeded() {
	c.mu.Lock()
	defer c.mu.Unlock()
	needed := false
	for _, j := range c.jobs {
		needed = needed || c.right.last() && j.snapshot().Peer != nil
	}
	switch {
	case needed && c.server == nil && c.base != nil && c.base.Err() == nil:
		server, err := c.openPeerServer()
		if err != nil {
			c.logger.Printf("folders: cannot listen for the other computer: %v", err)
			return
		}
		c.server = server
	case !needed && c.server != nil:
		_ = c.server.http.Close()
		c.server = nil
	}
}

func (c *Carrier) openPeerServer() (*peerServer, error) {
	certificate, err := c.credential.TLSCertificate(c.nodeID, c.now())
	if err != nil {
		return nil, err
	}
	address := c.listen
	if address == "" {
		address = ":" + strconv.Itoa(peerPort)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil && c.listen == "" {
		listener, err = net.Listen("tcp", ":0")
	}
	if err != nil {
		return nil, err
	}
	config := &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate}, ClientAuth: tls.RequireAnyClientCert,
		// Checked on every connection, also a resumed one.
		VerifyConnection: func(state tls.ConnectionState) error {
			if c.callerOf(state) == "" {
				return errStranger
			}
			return nil
		},
	}
	server := &http.Server{
		Handler: folders.Handler(peerRoute, desk{c}, func(r *http.Request) (string, error) {
			if r.TLS == nil {
				return "", errStranger
			}
			return c.callerOf(*r.TLS), nil
		}),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10, ErrorLog: c.logger,
		BaseContext: func(net.Listener) context.Context { return c.base },
	}
	go func() {
		if err := server.Serve(tls.NewListener(listener, config)); err != nil && !errors.Is(err, http.ErrServerClosed) {
			c.logger.Printf("folders: stopped listening: %v", err)
		}
	}()
	context.AfterFunc(c.base, func() { _ = server.Close() })
	host, _, _ := net.SplitHostPort(address)
	return &peerServer{http: server, port: listener.Addr().(*net.TCPAddr).Port, host: host}, nil
}

// addresses are where this computer might be reached.
func (s *peerServer) addresses() []string {
	if s.host != "" {
		return []string{s.host}
	}
	var found []string
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.IsGlobalUnicast() {
			found = append(found, network.IP.String())
		}
	}
	return found
}

// callerOf names the node behind a connection, by its key alone.
func (c *Carrier) callerOf(state tls.ConnectionState) string {
	if len(state.PeerCertificates) == 0 {
		return ""
	}
	key, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok {
		return ""
	}
	c.mu.Lock()
	jobs := make([]*job, 0, len(c.jobs))
	for _, j := range c.jobs {
		jobs = append(jobs, j)
	}
	c.mu.Unlock()
	for _, j := range jobs {
		if r := j.snapshot(); r.Peer != nil && bytes.Equal(r.Peer.PublicKey, key) {
			return r.Peer.NodeID
		}
	}
	return ""
}

func (j *job) reachable() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.reaches
}

// tryPeer finds an address at which the other node answers and proves itself.
func (c *Carrier) tryPeer(ctx context.Context, j *job) {
	r := j.snapshot()
	if r.Peer == nil {
		return
	}
	found := ""
	for _, address := range r.Peer.Addresses {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := c.clientFor(r.Peer, address).Hello(attempt)
		cancel()
		if err == nil {
			found = address
			break
		}
	}
	j.mu.Lock()
	j.reaches = found
	j.mu.Unlock()
}

func (c *Carrier) peerClient(j *job) *folders.Client {
	return c.clientFor(j.snapshot().Peer, j.reachable())
}

func (c *Carrier) clientFor(p *peer, address string) *folders.Client {
	transport := &http.Transport{
		MaxIdleConnsPerHost: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
		DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				certificate, err := c.credential.TLSCertificate(c.nodeID, c.now())
				return &certificate, err
			},
			// No authority vouches for a node. VerifyConnection compares its
			// key with the one in the signed order, which is stricter.
			InsecureSkipVerify: true, // #nosec G402 -- the key itself is pinned below.
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 {
					return errStranger
				}
				key, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
				if !ok || !bytes.Equal(key, p.PublicKey) {
					return errStranger
				}
				return nil
			},
		},
	}
	return &folders.Client{Base: "https://" + address + peerRoute, HTTP: &http.Client{Transport: transport}}
}

// desk answers the other node.
type desk struct{ c *Carrier }

func (d desk) order(caller, id string, action ...channelv1.FolderAction) (*job, record, error) {
	if j := d.c.job(id); j != nil {
		r := j.snapshot()
		for _, wanted := range action {
			if r.Action != wanted || r.Peer == nil || r.Peer.NodeID != caller {
				continue
			}
			if r.Action == channelv1.FolderAction_FOLDER_ACTION_HOLD && !r.holding() {
				if err := d.c.right.check(); err != nil {
					return nil, record{}, err
				}
			}
			return j, r, nil
		}
	}
	return nil, record{}, folders.Refuse(folders.ReasonNotKnown, "there is no such order")
}

// Offered lets the other node collect a folder, but only once home has failed
// to answer. Until then home is where it goes.
func (d desk) Offered(_ context.Context, caller, id string) (folders.Offer, error) {
	j, _, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER)
	if err != nil {
		return folders.Offer{}, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.alone || j.source == nil {
		return folders.Offer{}, folders.Refuse(folders.ReasonNotReady, "home may still answer")
	}
	return *j.record.Offer, nil
}

func (d desk) Source(_ context.Context, caller, id string) (*folders.Source, error) {
	j, _, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER)
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.alone || j.source == nil {
		return nil, folders.Refuse(folders.ReasonNotReady, "home may still answer")
	}
	return j.source, nil
}

func (d desk) Open(ctx context.Context, caller, id string, offer folders.Offer) (folders.Progress, error) {
	j, r, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_HOLD)
	if err != nil {
		return folders.Progress{}, err
	}
	if r.Done != "" {
		return folders.Progress{Stage: folders.StagePlaced, Done: r.Offer.Description.Bytes}, nil
	}
	if _, err := d.c.receiveFrom(j, offer); err != nil {
		return folders.Progress{}, err
	}
	// Not the receiver's own answer: after a crash it can be placed already
	// without being written down here.
	return d.Progress(ctx, caller, id)
}

// receiveFrom checks whose folder it is and that it is no larger than was
// agreed, then makes a place for it.
func (c *Carrier) receiveFrom(j *job, offer folders.Offer) (*folders.Receiver, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.over {
		return nil, errStopped
	}
	r := &j.record
	if !ed25519.Verify(r.Peer.PublicKey, folders.SignedPayload(r.ID, offer.Description), offer.Signature) {
		return nil, folders.Refuse(folders.ReasonNotAllowed, "the folder is not signed by the computer it should come from")
	}
	// An expected size is a guess, so twice as much is taken. Without a limit,
	// a rental gone wrong could fill this computer's disk.
	if limit := 2*r.ExpectBytes + folders.Spare; offer.Description.Need() > limit {
		return nil, folders.Refuse(folders.ReasonNoRoom, "the folder is far larger than was expected: %d bytes, at most %d", offer.Description.Need(), limit)
	}
	if j.receiver != nil && r.Offer != nil && r.Offer.Description.Digest() == offer.Description.Digest() {
		return j.receiver, nil
	}
	if j.receiver != nil {
		_ = j.receiver.Discard()
		j.receiver = nil
	}
	receiver, err := folders.OpenReceiver(r.ID, offer.Description, folders.Destination{Path: c.waitingDir(r.ID), IfThere: folders.IfThereReplace}, c.rooms)
	if err != nil {
		return nil, err
	}
	r.Offer = &offer
	if err := c.save(*r); err != nil {
		receiver.Close()
		return nil, folders.Refuse(folders.ReasonCannotWrite, "%v", err)
	}
	j.receiver = receiver
	return receiver, nil
}

func (d desk) Receiver(_ context.Context, caller, id string) (*folders.Receiver, error) {
	j, r, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_HOLD)
	if err != nil {
		return nil, err
	}
	if r.Offer == nil {
		return nil, folders.Refuse(folders.ReasonNotReady, "nothing was offered")
	}
	return d.c.receiveFrom(j, *r.Offer) // Reopens the stage after a restart.
}

func (d desk) Progress(ctx context.Context, caller, id string) (folders.Progress, error) {
	j, r, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_HOLD)
	if err != nil {
		return folders.Progress{}, err
	}
	if r.Done == "" {
		receiver, err := d.Receiver(ctx, caller, id)
		if err != nil {
			return folders.Progress{}, err
		}
		if stage, _ := receiver.Stage(); stage != folders.StagePlaced {
			return receiver.Answer()
		}
		if err := d.c.keepHeld(j); err != nil {
			return folders.Progress{}, err
		}
		r = j.snapshot()
	}
	return folders.Progress{Stage: folders.StagePlaced, Done: r.Offer.Description.Bytes}, nil
}

func (d desk) Finish(ctx context.Context, caller, id string) (folders.Progress, error) {
	_, r, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_HOLD)
	if err != nil {
		return folders.Progress{}, err
	}
	if r.Done == "" {
		receiver, err := d.Receiver(ctx, caller, id)
		if err != nil {
			return folders.Progress{}, err
		}
		receiver.FinishSoon(d.c.base)
	}
	return d.Progress(ctx, caller, id)
}

func (d desk) Report(_ context.Context, caller, id string, report folders.Report) error {
	j, _, err := d.order(caller, id, channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER)
	if err != nil {
		return err
	}
	if report.State != folders.ReportPlaced {
		return nil
	}
	return d.c.update(j, func(r *record) { r.Given = true })
}
