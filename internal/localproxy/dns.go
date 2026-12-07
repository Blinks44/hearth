package localproxy

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"

	"golang.org/x/net/dns/dnsmessage"
)

// testDNS is a minimal loopback-only UDP DNS responder answering A/AAAA queries
// for *.test. with 127.0.0.1 / ::1. Used on macOS alongside /etc/resolver/test.
type testDNS struct {
	conn net.PacketConn
	addr string
	done chan struct{}
	once sync.Once
}

func startTestDNS(port int) (*testDNS, error) {
	if port < 0 {
		port = DefaultDNSPort
	}
	conn, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("localproxy dns listen: %w", err)
	}
	d := &testDNS{
		conn: conn,
		addr: conn.LocalAddr().String(),
		done: make(chan struct{}),
	}
	go d.serve()
	return d, nil
}

func (d *testDNS) Addr() string {
	return d.addr
}

func (d *testDNS) Close() {
	d.once.Do(func() {
		_ = d.conn.Close()
		<-d.done
	})
}

func (d *testDNS) serve() {
	defer close(d.done)
	buf := make([]byte, 512)
	for {
		n, addr, err := d.conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		resp, ok := buildDNSResponse(buf[:n])
		if !ok {
			continue
		}
		_, _ = d.conn.WriteTo(resp, addr)
	}
}

func buildDNSResponse(query []byte) ([]byte, bool) {
	var p dnsmessage.Parser
	hdr, err := p.Start(query)
	if err != nil || hdr.Response {
		return nil, false
	}
	q, err := p.Question()
	if err != nil {
		return nil, false
	}

	name := strings.ToLower(q.Name.String())
	isTest := strings.HasSuffix(name, ".test.") && len(name) > len(".test.")

	respHdr := dnsmessage.Header{
		ID:                 hdr.ID,
		Response:           true,
		Authoritative:      true,
		RecursionDesired:   hdr.RecursionDesired,
		RecursionAvailable: false,
		RCode:              dnsmessage.RCodeSuccess,
	}
	if !isTest {
		respHdr.RCode = dnsmessage.RCodeNameError
	}

	b := dnsmessage.NewBuilder(make([]byte, 0, 128), respHdr)
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		return nil, false
	}
	if err := b.Question(q); err != nil {
		return nil, false
	}
	if isTest {
		if err := b.StartAnswers(); err != nil {
			return nil, false
		}
		rh := dnsmessage.ResourceHeader{
			Name:  q.Name,
			Class: dnsmessage.ClassINET,
			TTL:   60,
		}
		switch q.Type {
		case dnsmessage.TypeA:
			rh.Type = dnsmessage.TypeA
			_ = b.AResource(rh, dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}})
		case dnsmessage.TypeAAAA:
			rh.Type = dnsmessage.TypeAAAA
			_ = b.AAAAResource(rh, dnsmessage.AAAAResource{AAAA: [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}})
		case dnsmessage.TypeALL:
			rh.Type = dnsmessage.TypeA
			_ = b.AResource(rh, dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}})
			rh.Type = dnsmessage.TypeAAAA
			_ = b.AAAAResource(rh, dnsmessage.AAAAResource{AAAA: [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}})
		}
	}
	out, err := b.Finish()
	if err != nil {
		return nil, false
	}
	return out, true
}
