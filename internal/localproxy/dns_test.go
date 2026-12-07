package localproxy

import (
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestTestDNSResponder(t *testing.T) {
	t.Parallel()

	d, err := startTestDNS(0)
	if err != nil {
		t.Fatalf("startTestDNS: %v", err)
	}
	defer d.Close()

	query := func(name string, typ dnsmessage.Type) (dnsmessage.Header, []dnsmessage.Resource) {
		t.Helper()
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 42, RecursionDesired: true})
		_ = b.StartQuestions()
		_ = b.Question(dnsmessage.Question{
			Name:  dnsmessage.MustNewName(name),
			Type:  typ,
			Class: dnsmessage.ClassINET,
		})
		pkt, err := b.Finish()
		if err != nil {
			t.Fatalf("build query: %v", err)
		}
		conn, err := net.DialTimeout("udp", d.Addr(), 2*time.Second)
		if err != nil {
			t.Fatalf("dial udp: %v", err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Write(pkt); err != nil {
			t.Fatalf("write udp: %v", err)
		}
		buf := make([]byte, 512)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("read udp: %v", err)
		}
		var p dnsmessage.Parser
		hdr, err := p.Start(buf[:n])
		if err != nil {
			t.Fatalf("parse header: %v", err)
		}
		_ = p.SkipAllQuestions()
		ans, err := p.AllAnswers()
		if err != nil {
			t.Fatalf("parse answers: %v", err)
		}
		return hdr, ans
	}

	// *.test. A -> 127.0.0.1
	hdr, ans := query("portal-app.test.", dnsmessage.TypeA)
	if hdr.RCode != dnsmessage.RCodeSuccess || len(ans) != 1 {
		t.Fatalf("A portal-app.test: rcode=%v ans=%v", hdr.RCode, ans)
	}
	if ar, ok := ans[0].Body.(*dnsmessage.AResource); !ok || ar.A != [4]byte{127, 0, 0, 1} {
		t.Fatalf("A answer = %#v, want 127.0.0.1", ans[0].Body)
	}

	// *.test. AAAA -> ::1
	hdr, ans = query("portal-app.test.", dnsmessage.TypeAAAA)
	if hdr.RCode != dnsmessage.RCodeSuccess || len(ans) != 1 {
		t.Fatalf("AAAA portal-app.test: rcode=%v ans=%v", hdr.RCode, ans)
	}
	if aaaa, ok := ans[0].Body.(*dnsmessage.AAAAResource); !ok || aaaa.AAAA != [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1} {
		t.Fatalf("AAAA answer = %#v, want ::1", ans[0].Body)
	}

	// Non-.test domain -> NXDOMAIN
	hdr, ans = query("example.com.", dnsmessage.TypeA)
	if hdr.RCode != dnsmessage.RCodeNameError || len(ans) != 0 {
		t.Fatalf("example.com: rcode=%v ans=%v, want NXDOMAIN", hdr.RCode, ans)
	}
}
